package cli

import (
	"path/filepath"
	"testing"

	"github.com/brunodcdo/open-turkey/internal/db"
)

func TestPrepareQuickBlock(t *testing.T) {
	database, err := db.OpenDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	// First use creates the block.
	if active, err := prepareQuickBlock(database); err != nil || active {
		t.Fatalf("first call: active=%v err=%v; want inactive, nil", active, err)
	}
	if err := database.AddSites(quickBlock, []string{"a.com"}); err != nil {
		t.Fatal(err)
	}

	// Inactive: the next one-off starts empty.
	if _, err := prepareQuickBlock(database); err != nil {
		t.Fatal(err)
	}
	if d, _ := database.GetBlock(quickBlock); len(d.Sites) != 0 {
		t.Errorf("inactive quick block kept sites %v; want a fresh block", d.Sites)
	}

	// Active: entries are kept so the call can only add to them.
	if err := database.AddSites(quickBlock, []string{"a.com"}); err != nil {
		t.Fatal(err)
	}
	if err := database.ActivateBlock(quickBlock, false, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if active, err := prepareQuickBlock(database); err != nil || !active {
		t.Fatalf("active block: active=%v err=%v; want active, nil", active, err)
	}
	if d, _ := database.GetBlock(quickBlock); len(d.Sites) != 1 {
		t.Errorf("active quick block lost its sites: %v", d.Sites)
	}
}
