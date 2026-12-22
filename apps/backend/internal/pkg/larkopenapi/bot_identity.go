package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// CurrentBotOpenID uses the same official bot/v3/info contract as the SDK
// channel. This client is already scoped to one app/environment. The history
// workers do not own an interactive Channel, so they share this bounded cache.
func (c *Client) CurrentBotOpenID(ctx context.Context) (string, error) {
	if c == nil || !c.Ready() {
		return "", fmt.Errorf("bot identity client unavailable")
	}
	c.botIdentityMu.Lock()
	defer c.botIdentityMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if time.Now().Before(c.botIdentityUntil) {
		if c.botIdentityID == "" {
			return "", fmt.Errorf("bot identity temporarily unavailable")
		}
		return c.botIdentityID, nil
	}
	var out struct {
		Code int `json:"code"`
		Bot  struct {
			OpenID string `json:"open_id"`
		} `json:"bot"`
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := c.doJSON(readCtx, http.MethodGet, c.cfg.BaseURL+"/open-apis/bot/v3/info", nil, &out)
	if err != nil || out.Code != 0 || !strings.HasPrefix(out.Bot.OpenID, "ou_") || strings.TrimSpace(out.Bot.OpenID) != out.Bot.OpenID {
		c.botIdentityID = ""
		c.botIdentityUntil = time.Now().Add(10 * time.Second)
		return "", fmt.Errorf("bot identity lookup unavailable")
	}
	c.botIdentityID = out.Bot.OpenID
	c.botIdentityUntil = time.Now().Add(time.Hour)
	return c.botIdentityID, nil
}
