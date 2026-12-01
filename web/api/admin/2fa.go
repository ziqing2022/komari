package admin

import (
	"image/png"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/komari-monitor/komari/database/accounts"
	"github.com/komari-monitor/komari/database/auditlog"
	"github.com/komari-monitor/komari/utils"
	"github.com/komari-monitor/komari/web/api"
	"github.com/pquerna/otp/totp"
)

func Generate2FA(c *gin.Context) {
	secret, img, err := accounts.Generate2Fa()
	if err != nil {
		api.RespondError(c, 500, "Failed to generate 2FA: "+err.Error())
		return
	}
	c.SetCookie("2fa_secret", secret, 1800, "/", "", utils.GetScheme(c) == "https", true)
	c.Header("Content-Type", "image/png")
	c.Writer.WriteHeader(200)
	png.Encode(c.Writer, img)
}

func Get2FAInfo(c *gin.Context) {
	secret, _ := c.Cookie("2fa_secret")
	api.RespondSuccess(c, gin.H{
		"pending_secret": secret,
	})
}

func Enable2FA(c *gin.Context) {
	uuid, _ := c.Get("uuid")
	secret, _ := c.Cookie("2fa_secret")
	code := c.Query("code")
	if secret == "" || uuid == nil || code == "" {
		api.RespondError(c, 400, "2FA secret or code not provided")
		return
	}
	actor := c.GetString("uuid")
	rateKey := "enable:" + actor
	if _, ok := api.TwoFAAttemptLimiter.Allow(rateKey); !ok {
		api.RespondError(c, http.StatusTooManyRequests, "Too many failed 2FA attempts, please try again later")
		return
	}
	if !totp.Validate(code, secret) {
		api.TwoFAAttemptLimiter.RecordFailure(rateKey)
		api.RespondError(c, 400, "Invalid 2FA code")
		return
	}
	api.TwoFAAttemptLimiter.Reset(rateKey)
	err := accounts.Enable2Fa(uuid.(string), secret)
	if err != nil {
		api.RespondError(c, 500, "Failed to enable 2FA: "+err.Error())
		return
	}
	c.SetCookie("2fa_secret", "", -1, "/", "", utils.GetScheme(c) == "https", true)
	auditlog.Log(c.ClientIP(), actor, "2FA enabled: user="+auditlog.FormatUserUUID(actor), "warn")

	api.RespondSuccess(c, "2FA enabled successfully")
}

func Disable2FA(c *gin.Context) {
	uuid, _ := c.Get("uuid")
	err := accounts.Disable2Fa(uuid.(string))
	if err != nil {
		api.RespondError(c, 500, "Failed to disable 2FA: "+err.Error())
		return
	}
	actor := c.GetString("uuid")
	auditlog.Log(c.ClientIP(), actor, "2FA disabled: user="+auditlog.FormatUserUUID(actor), "warn")
	api.RespondSuccess(c, "")
}

func Verify2FA(c *gin.Context) {
	if err := api.VerifySensitive2FA(c); err != nil {
		api.RespondError(c, 401, err.Error())
		return
	}
	api.RespondSuccess(c, gin.H{"verified": true})
}
