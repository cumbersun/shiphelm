package cosignalauth

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestUserInfoReturnsVerifiedUserProfile(t *testing.T) {
	s := testService(t)
	if err := s.DB.Exec("CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, avatar_url TEXT, deleted_at DATETIME)").Error; err != nil {
		t.Fatal(err)
	}
	s.DB.Exec("INSERT INTO users(id,username,avatar_url) VALUES (?,?,?)", "u1", "Snow", "https://images.example/avatar.png")
	s.DB.Create(&Grant{ID: "grant", UserID: "u1", ClientID: "cosignal", Scope: "openid", AccessHash: hash("access"), AccessExpiresAt: time.Now().Add(time.Hour)})
	h := HTTP{Service: s}
	req := httptest.NewRequest("GET", "/internal/v1/cosignal/oauth/userinfo?user_id=someone-else", nil)
	req.Header.Set("Authorization", "Bearer access")
	w := httptest.NewRecorder()
	h.UserInfo(w, req)
	var data map[string]any
	json.Unmarshal(w.Body.Bytes(), &data)
	if w.Code != 200 || data["name"] != "Snow" || data["picture"] != "https://images.example/avatar.png" || data["sub"] != "u1" {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	s.DB.Exec("UPDATE users SET avatar_url=NULL WHERE id='u1'")
	w = httptest.NewRecorder()
	h.UserInfo(w, req)
	data = nil
	json.Unmarshal(w.Body.Bytes(), &data)
	if w.Code != 200 || data["name"] != "Snow" || (data["picture"] != nil && data["picture"] != "") {
		t.Fatal(w.Body.String())
	}
	s.DB.Exec("UPDATE users SET deleted_at=? WHERE id='u1'", time.Now())
	w = httptest.NewRecorder()
	h.UserInfo(w, req)
	if w.Code == 200 {
		t.Fatal("deleted user profile returned")
	}
}
