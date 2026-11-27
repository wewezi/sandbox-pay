package db

import (
	"database/sql"
	"testing"
)

func version5RefundDatabase(t *testing.T) string {
	t.Helper()
	path := version1Database(t)
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`ALTER TABLE "payment_orders" ADD COLUMN "clientIp" TEXT;
ALTER TABLE "payment_orders" ADD COLUMN "clientLocation" TEXT;`); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func(*sql.Tx) error{migrateVersion3, migrateVersion4, migrateTeamVersion5,
		migrateDiagnosticsVersion5, migrateSandboxVersion5, migrateOperationsVersion5} {
		if err := step(tx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(`
UPDATE "payment_orders" SET "status"=1, "refundedAmount"=1 WHERE "orderNo"='A';
INSERT INTO "payment_orders" ("id","orderNo","amount","productName","payMethod","status","expireAt","foreignAmount","foreignCurrency","refundedAmount") VALUES
 ('paypal-known','paypal-known',100,'known FX','paypal',1,'2030-01-01',14,'USD',66),
 ('paypal-missing','paypal-missing',100,'unknown FX','paypal',1,'2030-01-01',NULL,NULL,33),
 ('paypal-manual','paypal-manual',100,'manual history','paypal',1,'2030-01-01',14,'USD',33),
 ('paypal-pending','paypal-pending',100,'pending request','paypal',3,'2030-01-01',14,'USD',0);
INSERT INTO "refund_operations" ("id","requestId","reason","orderNo","amount","tradeNo","status","createdAt","updatedAt") VALUES
 ('paypal-first','first','historical first','paypal-known',33,'trade-first','completed','2026-01-01','2026-01-01'),
 ('paypal-second','second','historical second','paypal-known',33,'trade-second','completed','2026-01-02','2026-01-02'),
 ('paypal-unknown','unknown','missing FX','paypal-missing',33,'trade-unknown','completed','2026-01-01','2026-01-01'),
 ('paypal-manual-refund','','manual refund','paypal-manual',33,'trade-manual','completed','2026-01-01','2026-01-01'),
 ('paypal-in-flight','in-flight','pending original amount','paypal-pending',33,'trade-pending','pending','2026-01-01','2026-01-01');
PRAGMA user_version=5;`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUpgradeVersion5PreservesOriginalProviderRefundAmounts(t *testing.T) {
	path := version5RefundDatabase(t)
	store, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"paypal-first", "paypal-second", "paypal-in-flight"} {
		op, err := store.Refunds.FindByID(id)
		if err != nil || op == nil || op.Amount != 33 || op.ProviderAmount == nil || *op.ProviderAmount != 5 ||
			op.ProviderCurrency == nil || *op.ProviderCurrency != "USD" {
			t.Fatalf("historical %s changed its original provider request: %+v, %v", id, op, err)
		}
	}
	native, err := store.Refunds.FindByID("old-refund")
	if err != nil || native == nil || native.Amount != 1 || native.ProviderAmount == nil || *native.ProviderAmount != 1 ||
		native.ProviderCurrency == nil || *native.ProviderCurrency != "CNY" || native.Reason != "existing reason" {
		t.Fatalf("CNY history was not preserved: %+v, %v", native, err)
	}
	var version, count int
	if err := store.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != latestSchemaVersion {
		t.Fatalf("refund migration version=%d err=%v", version, err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM "refund_operations"`).Scan(&count); err != nil || count != 6 {
		t.Fatalf("refund migration lost history: %d, %v", count, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	ops, err := reopened.Refunds.ListByOrderNo("paypal-known")
	if err != nil || len(ops) != 2 || ops[0].ProviderAmount == nil || *ops[0].ProviderAmount != 5 ||
		ops[1].ProviderAmount == nil || *ops[1].ProviderAmount != 5 {
		t.Fatalf("reopening reallocated historical provider cents: %+v, %v", ops, err)
	}
	row, err := reopened.Orders.FindByOrderNo("paypal-known", false)
	if err != nil || row == nil || row.Amount != 100 || row.RefundedAmount != 66 || row.ForeignAmount == nil || *row.ForeignAmount != 14 {
		t.Fatalf("original order balances changed: %+v, %v", row, err)
	}
}

func TestUpgradeVersion5DoesNotInventUnrecoverablePayPalAmounts(t *testing.T) {
	store, err := Open(version5RefundDatabase(t), "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, id := range []string{"paypal-unknown", "paypal-manual-refund"} {
		op, err := store.Refunds.FindByID(id)
		if err != nil || op == nil || op.Amount != 33 || op.Status != RefundCompleted || op.TradeNo == nil ||
			op.ProviderAmount != nil || op.ProviderCurrency != nil {
			t.Fatalf("unverifiable %s provider amount was fabricated or history changed: %+v, %v", id, op, err)
		}
	}
}

func TestRefundProviderMetadataRejectsIncompletePairs(t *testing.T) {
	store := newRepoStore(t)
	groupID := seedGroup(t, store)
	order := makeOrder()
	order.GroupID = &groupID
	if err := store.Orders.Insert(order); err != nil {
		t.Fatal(err)
	}
	currency := "USD"
	if err := store.Refunds.Insert(&RefundOperation{ID: "invalid-provider-pair", OrderNo: order.OrderNo,
		Amount: 1, ProviderCurrency: &currency, Status: RefundPending}); err == nil {
		t.Fatal("a provider currency without its fixed amount was accepted")
	}
}
