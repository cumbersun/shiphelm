package logic

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/transflow"
)

type pagingTransflowClient struct {
	mu        sync.Mutex
	pages     map[int]transflow.ListResult
	calls     []int
	pageSizes []int
}

func (c *pagingTransflowClient) List(_ context.Context, _ string, page, pageSize int) (transflow.ListResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, page)
	c.pageSizes = append(c.pageSizes, pageSize)
	result, ok := c.pages[page]
	if !ok {
		return transflow.ListResult{}, fmt.Errorf("unexpected page %d", page)
	}
	return result, nil
}

func TestListTranslationOrdersForSyncReadsEveryPage(t *testing.T) {
	client := &pagingTransflowClient{pages: map[int]transflow.ListResult{
		1: {Items: []transflow.ListItem{{OrderID: "order-1"}}, Pagination: transflow.Pagination{Page: 1, PageSize: 100, TotalPages: 2, HasNext: true}},
		2: {Items: []transflow.ListItem{{OrderID: "order-2"}}, Pagination: transflow.Pagination{Page: 2, PageSize: 100, TotalPages: 2, HasNext: false}},
	}}

	items, err := listTranslationOrdersForSync(context.Background(), client, "req-1")
	if err != nil {
		t.Fatalf("list translation orders: %v", err)
	}
	if len(items) != 2 || items[0].OrderID != "order-1" || items[1].OrderID != "order-2" {
		t.Fatalf("items = %+v", items)
	}
	if fmt.Sprint(client.calls) != "[1 2]" {
		t.Fatalf("pages = %v", client.calls)
	}
	if fmt.Sprint(client.pageSizes) != "[100 100]" {
		t.Fatalf("page sizes = %v", client.pageSizes)
	}
}

func TestRunTransflowRequirementSyncLimitsConcurrencyToTen(t *testing.T) {
	requirementIDs := make([]string, 25)
	for index := range requirementIDs {
		requirementIDs[index] = fmt.Sprintf("req-%02d", index)
	}
	var running atomic.Int32
	var maximum atomic.Int32
	err := runTransflowRequirementSync(context.Background(), requirementIDs, func(context.Context, string) error {
		current := running.Add(1)
		defer running.Add(-1)
		for {
			observed := maximum.Load()
			if current <= observed || maximum.CompareAndSwap(observed, current) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		return nil
	})
	if err != nil {
		t.Fatalf("run sync: %v", err)
	}
	if got := maximum.Load(); got != 10 {
		t.Fatalf("maximum concurrency = %d, want 10", got)
	}
}

func TestWorkerRelationEligibilityIgnoresFinalUnlinkedAndExpiredPending(t *testing.T) {
	now := time.Now().UTC()
	recent := now.Add(-time.Hour)
	expired := now.Add(-transflowPendingWindow).Add(-time.Second)
	link := transflow.OperationLink
	tests := []struct {
		row  transflow.Relation
		want bool
	}{
		{row: transflow.Relation{AssociationStatus: transflow.AssociationActive}, want: true},
		{row: transflow.Relation{AssociationStatus: transflow.AssociationActive, IsFinal: true}, want: false},
		{row: transflow.Relation{AssociationStatus: transflow.AssociationUnlinked}, want: false},
		{row: transflow.Relation{AssociationStatus: transflow.AssociationUnlinked, PendingOperation: &link, PendingStartedAt: &recent}, want: true},
		{row: transflow.Relation{AssociationStatus: transflow.AssociationActive, PendingOperation: &link, PendingStartedAt: &expired}, want: false},
	}
	for i, test := range tests {
		if got := workerRelationEligible(test.row, now.Add(-transflowPendingWindow)); got != test.want {
			t.Fatalf("case %d got=%v want=%v", i, got, test.want)
		}
	}
}
