package larkopenapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/logx"
)

type privacyRoundTrip func(*http.Request) (*http.Response, error)

func (f privacyRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLarkRequestErrorsExcludeResponsePIIAndCredentials(t *testing.T) {
	const marker = "synthetic-private-token-and-user@example.invalid"
	var logs bytes.Buffer
	logx.SetWriter(logx.NewWriter(&logs))
	t.Cleanup(func() { logx.SetWriter(logx.NewWriter(os.Stderr)) })
	for _, operation := range []string{"task-json", "send-http", "send-api", "token-api"} {
		t.Run(operation, func(t *testing.T) {
			for _, status := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
				c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
					if operation == "send-api" || operation == "token-api" {
						status = http.StatusOK
					}
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"code":1470403,"msg":"` + marker + `","private_url":"https://files.invalid/private?signature=` + marker + `"}`))
				})
				var err error
				switch operation {
				case "task-json":
					err = c.doJSON(context.Background(), http.MethodGet, c.cfg.BaseURL+"/fixture", nil, nil)
				case "send-http", "send-api":
					_, err = c.SendMessageWithUUID(context.Background(), marker, "open_id", "text", `{"text":"fixture"}`, "stable-intent")
				case "token-api":
					c.token = ""
					_, err = c.GetTodoTask(context.Background(), "test-guid")
				}
				if err == nil {
					t.Fatal("failure disappeared")
				}
				if strings.Contains(err.Error(), marker) {
					t.Fatal("upstream body leaked in returned error")
				}
			}
		})
	}
	if strings.Contains(logs.String(), marker) {
		t.Fatal("upstream message or recipient PII leaked into logs")
	}
}

func TestLarkTransportErrorsHideSignedURLAndKeepCancellation(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected server call") })
	c.client = &http.Client{Transport: privacyRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Get", URL: "https://files.invalid/private?signature=synthetic-secret", Err: context.DeadlineExceeded}
	})}
	for _, send := range []bool{false, true} {
		var err error
		if send {
			_, err = c.SendMessageWithUUID(context.Background(), "oc_fixture", "chat_id", "text", "fixture", "stable-intent")
		} else {
			err = c.doJSON(context.Background(), http.MethodGet, c.cfg.BaseURL+"/fixture", nil, nil)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("cancellation cause lost")
		}
		if strings.Contains(err.Error(), "synthetic-secret") || strings.Contains(err.Error(), "signature=") {
			t.Fatal("signed request URL leaked")
		}
	}
}

func TestLarkEvidenceReadFailuresDoNotExposeUpstreamBodyOrResourceTokens(t *testing.T) {
	const marker = "synthetic-private-resource-token"
	var logs bytes.Buffer
	logx.SetWriter(logx.NewWriter(&logs))
	t.Cleanup(func() { logx.SetWriter(logx.NewWriter(os.Stderr)) })
	calls := map[string]func(*Client) error{
		"document-title": func(c *Client) error { _, e := c.GetDocumentTitle(context.Background(), "doc-fixture"); return e },
		"document-blocks": func(c *Client) error {
			_, e := c.ListDocumentBlocks(context.Background(), ListDocumentBlocksParams{DocumentID: "doc-fixture"})
			return e
		},
		"wiki": func(c *Client) error {
			_, e := c.GetWikiNode(context.Background(), GetWikiNodeParams{Token: marker})
			return e
		},
		"sheets": func(c *Client) error {
			_, e := c.QuerySpreadsheetSheets(context.Background(), QuerySpreadsheetSheetsParams{SpreadsheetToken: marker})
			return e
		},
		"sheet-values": func(c *Client) error {
			_, e := c.ReadSpreadsheetValues(context.Background(), ReadSpreadsheetValuesParams{SpreadsheetToken: marker, Range: "sheet!A1:B2"})
			return e
		},
		"bitable": func(c *Client) error {
			_, e := c.SearchBitableRecords(context.Background(), SearchBitableRecordsParams{AppToken: marker, TableID: "table-fixture"})
			return e
		},
		"message": func(c *Client) error { _, e := c.GetMessageContents(context.Background(), "om_fixture"); return e },
		"reactions": func(c *Client) error {
			_, e := c.ListMessageReactions(context.Background(), "om_fixture", 50)
			return e
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			for _, status := range []int{http.StatusOK, http.StatusInternalServerError} {
				c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"code":99991672,"msg":"` + marker + `","private_url":"https://files.invalid?signature=` + marker + `"}`))
				})
				err := call(c)
				if err == nil {
					t.Fatal("failure disappeared")
				}
				if strings.Contains(err.Error(), marker) {
					t.Fatal("private evidence body exposed")
				}
			}
		})
	}
	if strings.Contains(logs.String(), marker) {
		t.Fatal("resource token or response leaked into logs")
	}
}
