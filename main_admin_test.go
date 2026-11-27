package main

import (
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"sandbox-pay/internal/db"
)

func TestCreateAdminInvalidRoleCannotCreateOrChangeCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.db")
	t.Setenv("DB_FILE", path)
	t.Setenv("ADMIN_ROLE", "SuperAdmin")
	const originalPassword = "original-test-password"
	if status := runCreateAdmin([]string{"existing-admin", originalPassword, db.RoleAdmin}); status != 0 {
		t.Fatal(status)
	}
	for _, name := range []string{"existing-admin", "new-admin"} {
		if status := runCreateAdmin([]string{name, "changed-test-password", "Admn"}); status == 0 {
			t.Fatal("invalid role was accepted")
		}
	}
	store, err := db.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	user, err := store.Users.FindByUsername("existing-admin")
	if err != nil || user == nil {
		t.Fatalf("existing user lost: %v", err)
	}
	if user.Role != db.RoleAdmin || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(originalPassword)) != nil {
		t.Fatal("invalid role changed the existing account's permissions or password")
	}
	if user, err := store.Users.FindByUsername("new-admin"); err != nil || user != nil {
		t.Fatalf("invalid role created a new account: %v", err)
	}
}
