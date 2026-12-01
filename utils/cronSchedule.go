package utils

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/internal/scheduler"
	v2 "github.com/komari-monitor/komari/protocol/v2"
	logger "github.com/komari-monitor/komari/utils/log"
	agent_runtime "github.com/komari-monitor/komari/web/agent"
)

// CronFailureNotifierFunc 定时任务失败告警回调函数
type CronFailureNotifierFunc func(task *models.CronTask, clientUUID string, exitCode int, output string)

// OnCronFailure 全局告警回调（由 server runtime 初始化注入，避免包循环引用）
var OnCronFailure CronFailureNotifierFunc

// ExecuteCronTask 执行指定定时任务并真实下发给目标 Agent 节点
func ExecuteCronTask(task *models.CronTask) (string, error) {
	if task == nil || strings.TrimSpace(task.Command) == "" {
		return "", fmt.Errorf("task or command is empty")
	}

	db := dbcore.GetDBInstance()

	// 1. 筛选目标节点
	var targetUUIDs []string
	isAll := len(task.TargetNodes) == 0
	if !isAll && len(task.TargetNodes) == 1 {
		first := strings.ToLower(strings.TrimSpace(task.TargetNodes[0]))
		if first == "all" || first == "" {
			isAll = true
		}
	}

	if isAll {
		var clientRecords []models.Client
		_ = db.Select("uuid").Find(&clientRecords).Error
		for _, c := range clientRecords {
			targetUUIDs = append(targetUUIDs, c.UUID)
		}
		for _, uuid := range agent_runtime.GetConnectedClientUUIDs() {
			found := false
			for _, u := range targetUUIDs {
				if u == uuid {
					found = true
					break
				}
			}
			if !found {
				targetUUIDs = append(targetUUIDs, uuid)
			}
		}
	} else {
		for _, node := range task.TargetNodes {
			trimmed := strings.TrimSpace(node)
			if trimmed != "" && trimmed != "all" {
				targetUUIDs = append(targetUUIDs, trimmed)
			}
		}
	}

	// 2. 统计节点在线状态
	var onlineClients, queuedClients, offlineClients []string
	for _, uuid := range targetUUIDs {
		if client := agent_runtime.GetConnectedClient(uuid); client != nil {
			onlineClients = append(onlineClients, uuid)
		} else if agent_runtime.IsAgentOnline(uuid) {
			queuedClients = append(queuedClients, uuid)
		} else {
			offlineClients = append(offlineClients, uuid)
		}
	}

	bareID := strings.TrimPrefix(strings.TrimPrefix(task.Id, "cron-"), "task-")
	taskId := fmt.Sprintf("cron-%s-%s", bareID, GenerateRandomString(8))
	taskClients := append(append([]string{}, onlineClients...), queuedClients...)
	taskClients = append(taskClients, offlineClients...)

	now := time.Now().UTC()

	// 3. 记录任务至数据库
	if len(taskClients) > 0 {
		taskRecord := models.Task{
			TaskId:  taskId,
			Clients: models.StringArray(taskClients),
			Command: task.Command,
		}
		if err := db.Create(&taskRecord).Error; err != nil {
			logger.Warnf("cron", "Failed to create task in DB: %v", err)
		}
		taskResults := make([]models.TaskResult, 0, len(taskClients))
		for _, client := range onlineClients {
			taskResults = append(taskResults, models.TaskResult{
				TaskId:    taskId,
				Client:    client,
				CreatedAt: now,
			})
		}
		for _, client := range queuedClients {
			taskResults = append(taskResults, models.TaskResult{
				TaskId:    taskId,
				Client:    client,
				CreatedAt: now,
			})
		}
		offlineCode := -1
		for _, client := range offlineClients {
			taskResults = append(taskResults, models.TaskResult{
				TaskId:     taskId,
				Client:     client,
				Result:     "Client offline!",
				ExitCode:   &offlineCode,
				FinishedAt: &now,
				CreatedAt:  now,
			})
		}
		if len(taskResults) > 0 {
			_ = db.CreateInBatches(&taskResults, 200).Error
		}

		// 异步清理该定时任务超过 2 个批次的历史记录，确保数据库体积绝不无限膨胀
		go func(cid string) {
			dbInst := dbcore.GetDBInstance()
			bID := strings.TrimPrefix(strings.TrimPrefix(cid, "cron-"), "task-")
			p1 := fmt.Sprintf("cron-%s-%%", bID)
			p2 := fmt.Sprintf("cron-%s-%%", cid)
			p3 := fmt.Sprintf("cron-cron-%s-%%", bID)
			p4 := fmt.Sprintf("task-%s-%%", bID)

			var oldIDs []string
			_ = dbInst.Model(&models.Task{}).
				Where("task_id LIKE ? OR task_id LIKE ? OR task_id LIKE ? OR task_id LIKE ? OR task_id = ? OR task_id = ?",
					p1, p2, p3, p4, cid, bID).
				Order("rowid desc").
				Offset(2).
				Limit(1000).
				Pluck("task_id", &oldIDs).Error

			if len(oldIDs) > 0 {
				_ = dbInst.Where("task_id IN (?)", oldIDs).Delete(&models.TaskResult{}).Error
				_ = dbInst.Where("task_id IN (?)", oldIDs).Delete(&models.Task{}).Error
			}
		}(task.Id)
	}

	// 4. 下发给在线节点与排队节点（统一通过 SafeConn + 超时与重试队列）
	for _, uuid := range onlineClients {
		agent_runtime.DispatchV2Event(uuid, v2.MethodAgentExec, v2.ExecParams{TaskID: taskId, Command: task.Command})
	}
	for _, uuid := range queuedClients {
		agent_runtime.DispatchV2Event(uuid, v2.MethodAgentExec, v2.ExecParams{TaskID: taskId, Command: task.Command})
	}

	// 5. 更新 CronTask 运行摘要（定向 Updates 避免全行 Save 覆盖并发编辑）
	exitCode := 0
	if len(onlineClients) == 0 && len(queuedClients) == 0 && len(offlineClients) > 0 {
		exitCode = -1
		if task.NotifyOnFailure && OnCronFailure != nil {
			OnCronFailure(task, "", -1, "所有目标节点均处于离线状态，指令未能下发")
		}
	}
	task.LastRunAt = &now
	task.LastExitCode = &exitCode
	summary := fmt.Sprintf("[%s] Dispatched to %d node(s) (online: %d, queued: %d, offline: %d)",
		now.Format("2006-01-02 15:04:05"), len(taskClients), len(onlineClients), len(queuedClients), len(offlineClients))
	task.LastResult = summary
	task.UpdatedAt = now

	// 任务执行后，根据配置的周期或 Cron 表达式自动推算并更新下次调度时间，避免时间倒挂与滞后
	updateFields := map[string]interface{}{
		"last_run_at":    &now,
		"last_exit_code": &exitCode,
		"last_result":    summary,
		"updated_at":     now,
	}
	if task.Enabled {
		task.NextRunAt = ComputeNextCronRun(task, now)
		updateFields["next_run_at"] = task.NextRunAt
	}

	_ = db.Model(&models.CronTask{}).Where("id = ?", task.Id).Updates(updateFields).Error

	return taskId, nil
}

// ValidateCronSpec 校验 Cron 表达式是否有效。
func ValidateCronSpec(spec string) error {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return fmt.Errorf("cron expression cannot be empty")
	}
	if _, err := scheduler.Parse(trimmed); err != nil {
		return fmt.Errorf("invalid cron expression: %w", err)
	}
	return nil
}

// ComputeNextCronRun 根据任务调度配置计算下次运行时间（兼容 preset/interval 与 cron）。
func ComputeNextCronRun(task *models.CronTask, now time.Time) *time.Time {
	if task == nil || !task.Enabled {
		return nil
	}
	if task.ScheduleType == "cron" {
		spec := strings.TrimSpace(task.CronExpression)
		if spec != "" {
			if s, err := scheduler.Parse(spec); err == nil {
				nextRun := s.Next(now).UTC()
				if !nextRun.IsZero() {
					return &nextRun
				}
			}
		}
		return nil
	}
	interval := task.IntervalMinutes
	if interval <= 0 {
		interval = 30
	}
	nextRun := now.Add(time.Duration(interval) * time.Minute).UTC()
	return &nextRun
}

// resolveScheduledFirstRun 计算任务重载后真实的首次触发时刻，保持原有 NextRunAt 不因重启/编辑其它任务被重置，
// 对已错过调度窗口的周期性任务在宽限延迟后补执行，并同步持久化对齐 DB。
func resolveScheduledFirstRun(task *models.CronTask, now time.Time) (time.Time, bool) {
	if task == nil || !task.Enabled {
		return time.Time{}, false
	}

	if task.ScheduleType == "cron" {
		next := ComputeNextCronRun(task, now)
		if next == nil {
			return time.Time{}, false
		}
		if task.NextRunAt == nil || !task.NextRunAt.Equal(*next) {
			task.NextRunAt = next
			return *next, true
		}
		return *next, false
	}

	intervalMins := task.IntervalMinutes
	if intervalMins <= 0 {
		intervalMins = 30
	}
	interval := time.Duration(intervalMins) * time.Minute

	var planned time.Time
	switch {
	case task.NextRunAt != nil && !task.NextRunAt.IsZero():
		planned = task.NextRunAt.UTC()
	case task.LastRunAt != nil && !task.LastRunAt.IsZero():
		planned = task.LastRunAt.UTC().Add(interval)
	default:
		planned = now.Add(interval).UTC()
	}

	if planned.After(now) {
		changed := task.NextRunAt == nil || !task.NextRunAt.Equal(planned)
		task.NextRunAt = &planned
		return planned, changed
	}

	// 已错过的周期任务：延迟 30 秒等待面板启动后 Agent 重新上线再补跑一次
	catchUp := now.Add(30 * time.Second).UTC()
	task.NextRunAt = &catchUp
	return catchUp, true
}

var cronReloadMu sync.Mutex

// ReloadCronSchedule 重新加载并注册所有启用的定时任务到系统调度器
func ReloadCronSchedule() error {
	cronReloadMu.Lock()
	defer cronReloadMu.Unlock()
	scheduler.RemovePrefix("cron:")

	db := dbcore.GetDBInstance()
	var cronTasks []models.CronTask
	if err := db.Where("enabled = ?", true).Find(&cronTasks).Error; err != nil {
		return err
	}

	now := time.Now().UTC()
	for _, t := range cronTasks {
		task := t
		spec := ""
		if task.ScheduleType == "cron" && strings.TrimSpace(task.CronExpression) != "" {
			spec = strings.TrimSpace(task.CronExpression)
		} else {
			intervalMins := task.IntervalMinutes
			if intervalMins <= 0 {
				intervalMins = 30
			}
			spec = scheduler.Every(time.Duration(intervalMins) * time.Minute)
		}

		if spec != "" {
			firstRun, changed := resolveScheduledFirstRun(&task, now)
			if changed && task.NextRunAt != nil {
				_ = db.Model(&models.CronTask{}).Where("id = ?", task.Id).Update("next_run_at", task.NextRunAt).Error
			}
			jobName := fmt.Sprintf("cron:%s", task.Id)
			err := scheduler.AddContextFuncAt(jobName, spec, firstRun, func(ctx context.Context) {
				var current models.CronTask
				if err := db.Where("id = ?", task.Id).First(&current).Error; err == nil && current.Enabled {
					_, _ = ExecuteCronTask(&current)
				}
			})
			if err != nil {
				logger.Warnf("cron", "Failed to schedule cron task %s (%s): %v", task.Id, spec, err)
			}
		}
	}
	return nil
}
