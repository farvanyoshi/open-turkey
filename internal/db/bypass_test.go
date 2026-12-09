package db

import (
	"path/filepath"
	"testing"
)

func TestBypassExpiry(t *testing.T) {
	d, err := OpenDB(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.SetBypass("kde", 200); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.ActiveBypasses(100); got["kde"] != 200 {
		t.Fatalf("want active kde bypass, got %v", got)
	}
	if got, _ := d.ActiveBypasses(200); len(got) != 0 {
		t.Fatalf("want expired, got %v", got)
	}
}
