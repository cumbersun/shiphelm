package logic

import "testing"

func TestHasHrOrPmoAccess(t *testing.T) {
	tests := []struct {
		name               string
		isSuperAdmin       bool
		resourcePoolAccess bool
		want               bool
	}{
		{name: "super admin", isSuperAdmin: true, want: true},
		{name: "resource pool access", resourcePoolAccess: true, want: true},
		{name: "no super admin or resource pool access", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasHrOrPmoAccess(tt.isSuperAdmin, tt.resourcePoolAccess); got != tt.want {
				t.Fatalf("hasHrOrPmoAccess(%v, %v) = %v, want %v", tt.isSuperAdmin, tt.resourcePoolAccess, got, tt.want)
			}
		})
	}
}
