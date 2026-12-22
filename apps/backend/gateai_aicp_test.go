package main

import "testing"

func TestSuppressLocalSQLLogs(t *testing.T) {
	called := false
	suppressLocalSQLLogs(true, func() { called = true })
	if !called {
		t.Fatal("local startup must disable SQLX statement logs")
	}

	called = false
	suppressLocalSQLLogs(false, func() { called = true })
	if called {
		t.Fatal("Nacos-backed startup must retain SQLX statement logs")
	}
}
