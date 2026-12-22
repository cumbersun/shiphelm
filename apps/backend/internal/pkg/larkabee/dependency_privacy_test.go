package larkabee

import (
	"context"
	"errors"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const dependencyPrivateMarker = "synthetic-private-signature-and-user@example.invalid"

type privateResourceGetter struct {
	response *larkim.GetMessageResourceResp
	err      error
}

func (f privateResourceGetter) Get(context.Context, *larkim.GetMessageResourceReq, ...larkcore.RequestOptionFunc) (*larkim.GetMessageResourceResp, error) {
	return f.response, f.err
}

type privateResourceReader struct{}

func (privateResourceReader) Read([]byte) (int, error) { return 0, errors.New(dependencyPrivateMarker) }
func TestAttachmentDependencyErrorsExcludePrivateUpstreamText(t *testing.T) {
	for _, tc := range []privateResourceGetter{
		{err: &url.Error{Op: "GET", URL: "https://files.invalid/?signature=" + dependencyPrivateMarker, Err: context.DeadlineExceeded}},
		{response: &larkim.GetMessageResourceResp{CodeError: larkcore.CodeError{Code: 99991672, Msg: dependencyPrivateMarker}}},
		{response: &larkim.GetMessageResourceResp{File: privateResourceReader{}}},
	} {
		_, err := (&sdkLarkResourceLookup{resources: tc}).GetMessageResource(context.Background(), "om_fixture", LarkAttachment{Type: "file", Key: "file_fixture"})
		if err == nil || strings.Contains(err.Error(), dependencyPrivateMarker) {
			t.Error("attachment failure missing or private upstream text leaked")
		}
		if tc.err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Error("timeout classification lost")
		}
	}
}
func TestLimenDependencyErrorsExcludePrivateURLAndKeepRunUncertainty(t *testing.T) {
	for _, operation := range []string{"create", "upload", "run", "stream"} {
		t.Run(operation, func(t *testing.T) {
			client, err := NewServerClient(ServerClientConfig{BaseURL: "https://limen.invalid", AssistantID: "fixture"}, &http.Client{Transport: streamRoundTripFunc(func(*http.Request) (*http.Response, error) {
				if operation == "stream" {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(privateResourceReader{}), Header: make(http.Header)}, nil
				}
				return nil, &url.Error{Op: "POST", URL: "https://limen.invalid/?signature=" + dependencyPrivateMarker, Err: context.DeadlineExceeded}
			})})
			if err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "create":
				_, err = client.createThread(context.Background(), "fixture", "")
			case "upload":
				_, err = client.UploadFiles(context.Background(), AskInput{}, []UploadFile{{Name: "fixture.txt", Data: []byte("fixture")}})
			default:
				_, _, err = client.run(context.Background(), "thread-fixture", AskInput{}, nil)
			}
			if err == nil || strings.Contains(err.Error(), dependencyPrivateMarker) {
				t.Error("Limen failure missing or private transport detail leaked")
			}
			if operation != "stream" && !errors.Is(err, context.DeadlineExceeded) {
				t.Error("timeout classification lost")
			}
			if (operation == "run" || operation == "stream") && !errors.Is(err, errRunMayBeInFlight) {
				t.Error("remote run uncertainty lost")
			}
		})
	}
}
