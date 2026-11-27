package routes

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"

	"sandbox-pay/internal/db"
	"sandbox-pay/internal/services"
)

func TestOrderStatisticsUseTransactionFilters(t *testing.T) {
	h := newHarness(t, nil)
	other, err := h.store.Groups.Insert("outside project", true)
	if err != nil {
		t.Fatal(err)
	}
	date := time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)
	fixtures := []struct {
		name    string
		amount  int64
		method  string
		status  int
		group   int64
		created time.Time
	}{
		{"selected-paid", 100, "native", db.StatusPaid, h.groupID, date},
		{"selected-pending", 900, "native", db.StatusPending, h.groupID, date},
		{"different-channel", 2000, "alipay", db.StatusPaid, h.groupID, date},
		{"different-day", 3000, "native", db.StatusPaid, h.groupID, date.Add(-time.Minute)},
		{"different-project", 4000, "native", db.StatusPaid, other.ID, date},
	}
	for _, item := range fixtures {
		if err := h.store.Orders.Insert(&db.PaymentOrder{ID: item.name, OrderNo: item.name,
			Amount: item.amount, ProductName: item.name, PayMethod: item.method, Status: item.status,
			ExpireAt: date.Add(time.Hour), GroupID: &item.group}); err != nil {
			t.Fatal(err)
		}
		if err := h.store.Orders.Update(item.name, map[string]any{"createdAt": item.created}); err != nil {
			t.Fatal(err)
		}
	}
	query := url.Values{"groupId": {fmt.Sprint(h.groupID)}, "payMethod": {"native"},
		"dateFrom": {"2026-11-26"}, "dateTo": {"2026-11-26"}, "utcOffset": {"480"}, "keyword": {"selected"}}
	for _, paidOnly := range []bool{false, true} {
		if paidOnly {
			query.Set("status", "1")
		}
		stats := h.do(t, reqSpec{Method: "GET", Path: "/v1/api/admin/stats?" + query.Encode(), Headers: h.auth})
		list := h.do(t, reqSpec{Method: "GET", Path: "/v1/api/admin/transactions?" + query.Encode(), Headers: h.auth})
		if stats.Status != 200 || list.Status != 200 {
			t.Fatalf("stats=%d list=%d", stats.Status, list.Status)
		}
		var summary struct {
			Data services.StatsResult `json:"data"`
		}
		var transactions struct {
			Data services.PageResult[services.TransactionItem] `json:"data"`
		}
		if err := json.Unmarshal([]byte(stats.Raw), &summary); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(list.Raw), &transactions); err != nil {
			t.Fatal(err)
		}
		wantTotal := int64(2)
		if paidOnly {
			wantTotal = 1
		}
		if summary.Data.Amount != 1 || summary.Data.SuccessCount != 1 || summary.Data.TotalCount != wantTotal ||
			transactions.Data.Total != wantTotal || int64(len(transactions.Data.Items)) != wantTotal ||
			summary.Data.SuccessRate == nil || *summary.Data.SuccessRate != 1/float64(wantTotal) {
			t.Fatalf("stats and list disagree: stats=%+v listTotal=%d", summary.Data, transactions.Data.Total)
		}
	}
}
