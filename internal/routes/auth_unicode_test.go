package routes

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
	"sandbox-pay/internal/db"
)

func TestExistingUnicodeCredentialsWorkThroughLoginAndSession(t *testing.T) {
	h := newHarness(t, nil)
	const username, password = "张三", "密码"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.Users.Insert(username, string(hash), db.RoleSuperAdmin); err != nil {
		t.Fatal(err)
	}
	response := h.do(t, reqSpec{Method: "POST", Path: "/v1/api/auth/login",
		Body: map[string]any{"username": username, "password": password}})
	if response.Status != 200 || response.data()["username"] != username {
		t.Fatalf("valid legacy UTF-8 credentials rejected: %d %s", response.Status, response.Raw)
	}
	token, ok := response.data()["token"].(string)
	if !ok || token == "" {
		t.Fatal("Unicode login did not issue a token")
	}
	session := h.do(t, reqSpec{Method: "GET", Path: "/v1/api/auth/session", Headers: map[string]string{"Authorization": "Bearer " + token}})
	if session.Status != 200 || session.data()["username"] != username {
		t.Fatalf("Unicode session identity lost: %d %s", session.Status, session.Raw)
	}
}
