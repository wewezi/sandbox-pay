package routes

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sandbox-pay/internal/db"
)

type changingCSVResponse struct {
	*httptest.ResponseRecorder
	change  func()
	changed bool
}

func (w *changingCSVResponse) Write(data []byte) (int, error) {
	if !w.changed {
		w.changed = true
		w.change()
	}
	return w.ResponseRecorder.Write(data)
}

func TestCSVExportsRetainSnapshotAcrossPages(t *testing.T) {
	for _, kind := range []string{"orders", "usage"} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t, nil)
			const originalGroup = "original export group"
			if err := h.store.Groups.Update(h.groupID, map[string]any{"name": originalGroup}); err != nil {
				t.Fatal(err)
			}
			created := time.Now().UTC().Add(-time.Hour)
			insert := func(name string) {
				t.Helper()
				if kind == "orders" {
					if err := h.store.Orders.Insert(&db.PaymentOrder{ID: name, OrderNo: name,
						Amount: 100, ProductName: "export fixture", PayMethod: "native", Status: db.StatusPaid,
						ExpireAt: time.Now().Add(time.Hour), GroupID: &h.groupID}); err != nil {
						t.Fatal(err)
					}
					if err := h.store.Orders.Update(name, map[string]any{"createdAt": created}); err != nil {
						t.Fatal(err)
					}
				} else if err := h.store.UsageLogs.Insert(&db.UsageLog{RequestID: name,
					Method: "GET", Path: "/gateway/query", StatusCode: 200, CreatedAt: created,
					GroupID: &h.groupID, GroupName: originalGroup}); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 201; i++ {
				insert(fmt.Sprintf("original-%03d", i))
			}
			recorder := httptest.NewRecorder()
			writer := &changingCSVResponse{ResponseRecorder: recorder, change: func() {
				insert("zz-added-during-export")
				if err := h.store.Groups.Update(h.groupID, map[string]any{"name": "renamed during export"}); err != nil {
					t.Fatal(err)
				}
				if kind == "orders" {
					if err := h.store.Orders.DeleteByOrderNo("original-000"); err != nil {
						t.Fatal(err)
					}
				} else {
					connection, err := sql.Open("sqlite", h.cfg.Get("DB_FILE"))
					if err != nil {
						t.Fatal(err)
					}
					defer connection.Close()
					if _, err := connection.Exec(`DELETE FROM "api_usage_logs" WHERE "requestId"=?`, "original-000"); err != nil {
						t.Fatal(err)
					}
				}
			}}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			request := httptest.NewRequest("GET", fmt.Sprintf("/v1/api/admin/operations/exports/%s.csv?groupId=%d", kind, h.groupID), nil).WithContext(ctx)
			request.Header.Set("Authorization", h.auth["Authorization"])
			h.handler.ServeHTTP(writer, request)
			if recorder.Code != 200 {
				t.Fatalf("export failed: %d", recorder.Code)
			}
			rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(recorder.Body.String(), "\ufeff"))).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 202 {
				t.Fatalf("wanted 201 data rows plus header, got %d rows", len(rows))
			}
			seen := map[string]bool{}
			groupColumn := 3
			if kind == "usage" {
				groupColumn = 5
			}
			for _, row := range rows[1:] {
				if seen[row[0]] || !strings.HasPrefix(row[0], "original-") {
					t.Fatalf("duplicate or post-snapshot row: %s", row[0])
				}
				seen[row[0]] = true
				if row[groupColumn] != originalGroup {
					t.Fatalf("metadata changed during export: %s", row[groupColumn])
				}
			}
			if !seen["original-000"] {
				t.Fatal("concurrent deletion changed the export snapshot")
			}
		})
	}
}
