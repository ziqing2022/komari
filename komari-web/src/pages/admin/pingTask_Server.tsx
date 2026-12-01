import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
} from "@/components/ui/table";
import { useNodeDetails } from "@/contexts/NodeDetailsContext";
import { usePingTask, type PingTask } from "@/contexts/PingTaskContext";
import { Button, Dialog, Flex, IconButton } from "@radix-ui/themes";
import { MoreHorizontal } from "lucide-react";
import React from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Selector } from "@/components/Selector";
import { AnimatePresence, motion } from "motion/react";
import { MOTION_TRANSITION } from "@/lib/motion";
import { skeletonText } from "@/components/ui/skeleton";
import { postPingTask } from "./pingTask/api";

/** 加载中的占位服务器行（外层 Skeletonize 画成条；不挂对话框，避免占位数据进入编辑） */
const PLACEHOLDER_SERVERS = Array.from({ length: 5 }, (_, i) => ({
  uuid: `__placeholder-${i}`,
  name: skeletonText(9 + (i % 3) * 2),
}));
// 服务器视图：按服务器聚合展示其绑定的任务，并可快速增删绑定
export const ServerView = ({
  pingTasks,
  loading = false,
}: {
  pingTasks: PingTask[];
  loading?: boolean;
}) => {
  const { t } = useTranslation();
  const { nodeDetail } = useNodeDetails();
  const { refresh } = usePingTask();
  const [editingServer, setEditingServer] = React.useState<{
    uuid: string;
    name: string;
  } | null>(null);
  const [selectedIds, setSelectedIds] = React.useState<string[]>([]);
  const [saving, setSaving] = React.useState(false);

  const sortedNodes = React.useMemo(
    () =>
      [...nodeDetail].sort((a, b) => {
        const wa = a.weight ?? 0;
        const wb = b.weight ?? 0;
        if (wa !== wb) return wa - wb;
        return a.name.localeCompare(b.name);
      }),
    [nodeDetail]
  );

  // Pre-index tasks per node once (O(T + N) instead of per-row O(N * T) scans).
  const ownedTasksByNode = React.useMemo(() => {
    const map = new Map<string, PingTask[]>();
    for (const task of pingTasks) {
      for (const uuid of task.clients || []) {
        let list = map.get(uuid);
        if (!list) {
          list = [];
          map.set(uuid, list);
        }
        list.push(task);
      }
    }
    return map;
  }, [pingTasks]);

  const selectableTasks = React.useMemo(
    () => pingTasks.filter((t) => t.id !== undefined),
    [pingTasks]
  );

  const openEditForServer = React.useCallback(
    (uuid: string, name: string) => {
      const owned = ownedTasksByNode.get(uuid) || [];
      setSelectedIds(owned.filter((t) => t.id !== undefined).map((t) => String(t.id)));
      setEditingServer({ uuid, name });
    },
    [ownedTasksByNode]
  );

  const handleSave = () => {
    if (!editingServer) return;
    const nodeUuid = editingServer.uuid;
    const selectedSet = new Set(selectedIds);
    setSaving(true);
    const toUpdate = pingTasks
      .filter((task) => task.id !== undefined)
      .filter((task) => {
        const hasBefore = !!task.clients?.includes(nodeUuid);
        const hasAfter = selectedSet.has(String(task.id));
        return hasBefore !== hasAfter;
      })
      .map((task) => {
        const hasAfter = selectedSet.has(String(task.id));
        const current = new Set(task.clients || []);
        if (hasAfter) current.add(nodeUuid);
        else current.delete(nodeUuid);
        return {
          id: task.id,
          name: task.name,
          type: task.type,
          target: task.target!,
          default_on: task.default_on || false,
          clients: Array.from(current),
          interval: task.interval,
        };
      });

    if (toUpdate.length === 0) {
      setEditingServer(null);
      setSaving(false);
      return;
    }

    postPingTask("/api/admin/ping/edit", { tasks: toUpdate }, t)
      .then(() => {
        toast.success(t("common.updated_successfully"));
        setEditingServer(null);
        refresh();
      })
      .catch((e) => toast.error(e.message))
      .finally(() => setSaving(false));
  };

  const renderRows = () =>
    sortedNodes.map((n) => (
      <ServerRow
        key={n.uuid}
        nodeUuid={n.uuid}
        nodeName={n.name}
        ownedTasks={ownedTasksByNode.get(n.uuid) || EMPTY_OWNED_TASKS}
        animate={sortedNodes.length <= 50}
        onEdit={openEditForServer}
      />
    ));

  return (
    <div className="km-page-admin-pingtask-server km-pingtask-server-list rounded-xl overflow-hidden">
      <Table>
        <TableHeader>
          <TableHead className="w-48">{t("common.server")}</TableHead>
          <TableHead>{t("ping.task")}</TableHead>
        </TableHeader>
        <TableBody>
          {loading ? (
            PLACEHOLDER_SERVERS.map((n) => (
              <tr key={n.uuid} className="km-ui-table-row border-b border-[var(--accent-2)]">
                <TableCell>{n.name}</TableCell>
                <TableCell>{skeletonText(16)}</TableCell>
              </tr>
            ))
          ) : sortedNodes.length <= 50 ? (
            <AnimatePresence initial={false}>{renderRows()}</AnimatePresence>
          ) : (
            renderRows()
          )}
        </TableBody>
      </Table>

      <Dialog.Root
        open={editingServer !== null}
        onOpenChange={(open) => {
          if (!open) setEditingServer(null);
        }}
      >
        <Dialog.Content maxWidth="450px" className="km-pingtask-server-form">
          <Dialog.Title>
            {t("common.server")} - {editingServer?.name}
          </Dialog.Title>
          <div className="mt-2">
            <Selector
              value={selectedIds}
              onChange={setSelectedIds}
              items={selectableTasks}
              getId={(task) => String(task.id)}
              getLabel={(task) => (
                <span className="text-sm">
                  {task.name}
                  {task.default_on && (
                    <span className="ml-2 text-xs text-accent-11">
                      {t("ping.default_on_short")}
                    </span>
                  )}
                  <span className="ml-2 text-xs text-gray-500">
                    {task.type}/{task.interval}s
                  </span>
                </span>
              )}
              headerLabel={t("ping.task")}
              searchPlaceholder={t("common.search", { defaultValue: "Search" })}
              filterItem={(item, keyword) =>
                String(item.name).toLowerCase().includes(keyword.toLowerCase())
              }
            />
          </div>
          <Flex gap="2" justify="end" mt="5">
            <Dialog.Close>
              <Button
                variant="soft"
                color="gray"
                type="button"
                onClick={() => setEditingServer(null)}
              >
                {t("common.cancel")}
              </Button>
            </Dialog.Close>
            <Button onClick={handleSave} disabled={saving}>
              {t("common.save")}
            </Button>
          </Flex>
        </Dialog.Content>
      </Dialog.Root>
    </div>
  );
};

const EMPTY_OWNED_TASKS: PingTask[] = [];

const ServerRow = React.memo(
  ({
    nodeUuid,
    nodeName,
    ownedTasks,
    animate,
    onEdit,
  }: {
    nodeUuid: string;
    nodeName: string;
    ownedTasks: PingTask[];
    animate: boolean;
    onEdit: (uuid: string, name: string) => void;
  }) => {
    const { t } = useTranslation();
    const joined = ownedTasks.map((t) => t.name).join(", ");
    const display = joined.length > 40 ? joined.slice(0, 40) + "..." : joined;
    const cells = (
      <>
        <TableCell>{nodeName}</TableCell>
        <TableCell>
          <Flex align="center" gap="2">
            {ownedTasks.length > 0 ? display : t("common.none")}
            <IconButton
              variant="ghost"
              title={t("common.select_tasks", "Select tasks")}
              aria-label={t("common.select_tasks", "Select tasks")}
              onClick={() => onEdit(nodeUuid, nodeName)}
            >
              <MoreHorizontal size={16} />
            </IconButton>
          </Flex>
        </TableCell>
      </>
    );

    if (!animate) {
      return (
        <tr className="km-ui-table-row transition-colors border-b border-[var(--accent-2)] hover:bg-[var(--accent-2)]">
          {cells}
        </tr>
      );
    }

    return (
      <motion.tr
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        transition={MOTION_TRANSITION.fadeIn}
        className="km-ui-table-row transition-colors border-b border-[var(--accent-2)] hover:bg-[var(--accent-2)]"
      >
        {cells}
      </motion.tr>
    );
  }
);
ServerRow.displayName = "ServerRow";
