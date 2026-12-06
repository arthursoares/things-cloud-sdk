package sync

import (
	"path/filepath"
	"testing"
	"time"

	things "github.com/arthursoares/things-cloud-sdk"
)

// TestViewMembershipByScheduleAndDate pins the Today/Anytime/Upcoming/Someday
// mapping. Today is decided by the date having arrived, in either start bucket:
// a deferred task whose day has come is due even before a device flips it to
// started, and a started task keeps carrying over until it is done.
func TestViewMembershipByScheduleAndDate(t *testing.T) {
	t.Parallel()
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	future := today.AddDate(0, 0, 7)

	seed := []*things.Task{
		{UUID: "started-today", Schedule: things.TaskScheduleAnytime, ScheduledDate: &today},
		{UUID: "started-carried", Schedule: things.TaskScheduleAnytime, ScheduledDate: &yesterday},
		{UUID: "deferred-due", Schedule: things.TaskScheduleSomeday, ScheduledDate: &yesterday},
		{UUID: "deferred-future", Schedule: things.TaskScheduleSomeday, ScheduledDate: &future},
		{UUID: "anytime", Schedule: things.TaskScheduleAnytime},
		{UUID: "someday", Schedule: things.TaskScheduleSomeday},
	}
	for _, task := range seed {
		if err := syncer.saveTask(task); err != nil {
			t.Fatal(err)
		}
	}

	state := syncer.State()
	cases := []struct {
		view  string
		query func(QueryOpts) ([]*things.Task, error)
		want  []string
	}{
		{"Today", state.TasksInToday, []string{"started-today", "started-carried", "deferred-due"}},
		{"Upcoming", state.TasksInUpcoming, []string{"deferred-future"}},
		{"Anytime", state.TasksInAnytime, []string{"anytime"}},
		{"Someday", state.TasksInSomeday, []string{"someday"}},
	}
	for _, tc := range cases {
		tasks, err := tc.query(QueryOpts{})
		if err != nil {
			t.Fatalf("%s: %v", tc.view, err)
		}
		got := map[string]bool{}
		for _, task := range tasks {
			got[task.UUID] = true
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s = %v, want %v", tc.view, keysOf(got), tc.want)
			continue
		}
		for _, uuid := range tc.want {
			if !got[uuid] {
				t.Errorf("%s missing %q (got %v)", tc.view, uuid, keysOf(got))
			}
		}
	}
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestTodayOrderGroupsByScheduledDate pins the Today ordering. today_index is
// counted from a reference date, so it is only comparable within one scheduled
// date; ordering by it alone interleaves days.
func TestTodayOrderGroupsByScheduledDate(t *testing.T) {
	t.Parallel()
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()

	now := time.Now()
	day := func(offset int) *time.Time {
		d := time.Date(now.Year(), now.Month(), now.Day()+offset, 0, 0, 0, 0, time.UTC)
		return &d
	}
	seed := []*things.Task{
		{UUID: "today-a", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(0), TodayIndex: 3610},
		{UUID: "today-b", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(0), TodayIndex: 4606},
		{UUID: "today-c", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(0), TodayIndex: 7130},
		{UUID: "carried-2d-a", Schedule: things.TaskScheduleAnytime, ScheduledDate: day(-2), TodayIndex: -7665},
		{UUID: "carried-2d-b", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(-2), TodayIndex: -7355},
		{UUID: "carried-5d", Schedule: things.TaskScheduleSomeday, ScheduledDate: day(-5), TodayIndex: 4335},
	}
	for _, task := range seed {
		if err := syncer.saveTask(task); err != nil {
			t.Fatal(err)
		}
	}

	tasks, err := syncer.State().TasksInToday(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, task := range tasks {
		got = append(got, task.UUID)
	}
	want := []string{"today-a", "today-b", "today-c", "carried-2d-a", "carried-2d-b", "carried-5d"}
	if len(got) != len(want) {
		t.Fatalf("Today = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Today order = %v, want %v", got, want)
		}
	}
}

// TestCompletedAndCanceledFiltering verifies normal views exclude terminal
// tasks and Logbook includes them.
func TestCompletedAndCanceledFiltering(t *testing.T) {
	t.Parallel()
	syncer, err := Open(filepath.Join(t.TempDir(), "things.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()

	now := time.Now()
	for _, task := range []*things.Task{
		{UUID: "pending", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusPending},
		{UUID: "completed", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusCompleted, CompletionDate: &now},
		{UUID: "canceled", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusCanceled, CompletionDate: &now},
	} {
		if err := syncer.saveTask(task); err != nil {
			t.Fatal(err)
		}
	}

	inbox, err := syncer.State().TasksInInbox(QueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 1 || inbox[0].UUID != "pending" {
		t.Fatalf("Inbox = %v, want pending only", keysOfTasks(inbox))
	}
	newer := now.Add(time.Hour)
	older := now.Add(-time.Hour)
	for _, task := range []*things.Task{
		{UUID: "canceled", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusCanceled, CompletionDate: &newer},
		{UUID: "trashed", Schedule: things.TaskScheduleInbox, Status: things.TaskStatusCompleted, CompletionDate: &older, InTrash: true},
	} {
		if err := syncer.saveTask(task); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		opts QueryOpts
		want []string
	}{
		{"exclude trashed", QueryOpts{}, []string{"canceled", "completed"}},
		{"include trashed", QueryOpts{IncludeTrashed: true}, []string{"canceled", "completed", "trashed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logbook, err := syncer.State().TasksInLogbook(tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			got := keysOfTasks(logbook)
			if len(got) != len(tc.want) {
				t.Fatalf("Logbook = %v, want %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("Logbook = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func keysOfTasks(tasks []*things.Task) []string {
	out := make([]string, len(tasks))
	for i, task := range tasks {
		out[i] = task.UUID
	}
	return out
}

// TestStartOfTomorrowUTCUsesLocalCalendarDay pins the view boundary to UTC
// midnight of the local calendar day. Local midnight is wrong in both
// directions: west of UTC it hides today's tasks from Today and tomorrow's
// from Upcoming.
func TestStartOfTomorrowUTCUsesLocalCalendarDay(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"UTC", "Europe/Berlin", "America/New_York", "Pacific/Auckland"} {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Skipf("time zone data unavailable: %v", err)
		}
		// 00:30 and 23:30 local on March 10 straddle the UTC date in most zones.
		for _, hour := range []int{0, 23} {
			now := time.Date(2026, 3, 10, hour, 30, 0, 0, loc)
			if got := startOfTomorrowUTC(now); !got.Equal(want) {
				t.Errorf("%s %02d:30: startOfTomorrowUTC = %v, want %v", name, hour, got, want)
			}
		}
	}
}
