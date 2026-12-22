package larkopenapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestTodoTaskHTTP403PreservesStructuredDenial(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":1470403,"msg":"Invoker is unauthorized to create a task. private-receipt"}`))
	})
	_, err := c.GetTodoTask(context.Background(), "task-one")
	var denied *TodoTaskAPIError
	if !errors.As(err, &denied) || denied.Code != 1470403 {
		t.Fatalf("definitive 403 lost structured code: %T", err)
	}
	if strings.Contains(err.Error(), "private-receipt") {
		t.Fatal("raw error body leaked")
	}
}
func TestTodoTaskHTTP403CannotBecomeTaskNotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":1470404,"msg":"permission rejected"}`))
	})
	_, err := c.GetTodoTask(context.Background(), "task-one")
	if err == nil || IsTodoTaskNotFound(err) {
		t.Fatal("403 must not authorize missing-task cleanup")
	}
}

func TestTodoTaskHTTP404PreservesStructuredMissingTask(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":1470404,"msg":"task not found"}`))
	})
	_, err := c.GetTodoTask(context.Background(), "original-guid")
	if !IsTodoTaskNotFound(err) {
		t.Fatalf("definitive missing task lost: %T", err)
	}
}
