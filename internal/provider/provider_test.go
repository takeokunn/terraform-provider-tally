package provider

import "testing"

func TestNew(t *testing.T) {
	if New("test")() == nil {
		t.Fatal("provider is nil")
	}
}
