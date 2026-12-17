package cli

import (
	"testing"
	"time"

	"github.com/brunodcdo/open-turkey/internal/schedule"
)

func TestParseBlockTime(t *testing.T) {
	now := time.Date(2027, 1, 1, 20, 30, 0, 0, time.UTC)
	start, err := parseBlockTime(now, "from", "22:00")
	if err != nil || start.Format(blockTimeLayout) != "2027-01-01 22:00" {
		t.Fatalf("start = %v, %v", start, err)
	}
	for _, test := range []struct {
		input string
		want  string
	}{
		{"06:00", "2027-01-02 06:00"},
		{"23:00", "2027-01-01 23:00"},
		{"2027-01-10 09:00", "2027-01-10 09:00"},
		{"2027-01-01 21:00", ""},
		{"2027-01-01 22:00", ""},
		{"25:00", ""},
		{"09:00junk", ""},
	} {
		got, err := parseBlockTime(start, "until", test.input)
		if test.want == "" {
			if err == nil {
				t.Errorf("%q accepted as %v", test.input, got)
			}
			continue
		}
		if err != nil || got.Format(blockTimeLayout) != test.want {
			t.Errorf("%q = %v, %v; want %s", test.input, got, err, test.want)
		}
	}
}

func TestRemoveOneTime(t *testing.T) {
	t.Setenv("OPEN_TURKEY_DB", t.TempDir()+"/t.db")
	database, err := openDB()
	if err != nil {
		t.Skip(err)
	}
	if err := database.CreateBlock("b", ""); err != nil {
		t.Skip(err)
	}
	now := time.Now()
	soon := now.Add(time.Hour)
	far := now.Add(5 * time.Hour)
	database.AddOneTimeWindow("b", soon, soon.Add(time.Hour))
	database.AddOneTimeWindow("b", far, far.Add(time.Hour))
	database.Close()

	if err := removeOneTime("b", 1, now); err == nil {
		t.Fatal("window within the freeze was removed")
	}
	if err := removeOneTime("b", 2, now); err != nil {
		t.Fatal(err)
	}
	if err := removeOneTime("b", 2, now); err == nil {
		t.Fatal("removed window still listed")
	}
}

func TestSkipOccurrenceFreeze(t *testing.T) {
	t.Setenv("OPEN_TURKEY_DB", t.TempDir()+"/t.db")
	database, err := openDB()
	if err != nil {
		t.Skip(err)
	}
	defer database.Close()
	if err := database.CreateBlock("b", ""); err != nil {
		t.Skip(err)
	}
	now := time.Date(2027, 1, 18, 7, 30, 0, 0, time.Local) // Monday
	if err := database.AddSchedule("b", schedule.Window{Days: schedule.AllDays, Start: 9 * 60, End: 17 * 60}); err != nil {
		t.Fatal(err)
	}
	if err := skipOccurrence(database, "b", 1, "", now); err == nil {
		t.Fatal("skipped an occurrence starting in 1h30")
	}
	if err := skipOccurrence(database, "b", 1, "2027-01-19", now); err != nil {
		t.Fatal(err)
	}
	skips, _ := database.ScheduleSkips("b")
	if len(skips) != 1 || skips[0].Date != "2027-01-19" {
		t.Fatalf("skips = %v", skips)
	}
	if err := unskipOccurrence(database, "b", 1, "2027-01-20"); err == nil {
		t.Fatal("unskipped a day that wasn't skipped")
	}
	if err := unskipOccurrence(database, "b", 1, ""); err != nil {
		t.Fatal(err)
	}
	if skips, _ = database.ScheduleSkips("b"); len(skips) != 0 {
		t.Fatalf("skips after unskip = %v", skips)
	}
	if err := unskipOccurrence(database, "b", 1, ""); err == nil {
		t.Fatal("unskip with nothing skipped succeeded")
	}
	early := now.Add(-2 * time.Hour) // 05:30: next occurrence is 3h30 away
	if err := skipOccurrence(database, "b", 1, "", early); err != nil {
		t.Fatal(err)
	}
}
