package rubric

import (
	"context"
	"sort"
	"sync"
)

// Keeper keeps one score per rubric per day: the day's last pass replaces
// its earlier ones.
type Keeper interface {
	// Keep stores the score as its rubric's score for its day.
	Keep(ctx context.Context, s Score) error
	// Before is the newest score kept for the rubric on a day before day,
	// or nil when there is none.
	Before(ctx context.Context, rubric, day string) (*Score, error)
	// Days are the rubric's kept scores from since, a day, oldest first.
	Days(ctx context.Context, rubric, since string) ([]Score, error)
}

// Memory keeps scores in the process, for a board that keeps no history:
// what it knows starts at its start.
type Memory struct {
	mu   sync.Mutex
	days map[string]map[string]Score
}

// Keep stores the score in place of the day's last.
func (m *Memory) Keep(_ context.Context, s Score) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.days == nil {
		m.days = map[string]map[string]Score{}
	}
	if m.days[s.Rubric] == nil {
		m.days[s.Rubric] = map[string]Score{}
	}
	m.days[s.Rubric][s.Day] = s
	// A board with no history keeps the last two years, as history does.
	if len(m.days[s.Rubric]) > 731 {
		days := m.sorted(s.Rubric)
		delete(m.days[s.Rubric], days[0])
	}
	return nil
}

func (m *Memory) sorted(rubric string) []string {
	days := make([]string, 0, len(m.days[rubric]))
	for d := range m.days[rubric] {
		days = append(days, d)
	}
	sort.Strings(days)
	return days
}

// Before is the newest score kept before day.
func (m *Memory) Before(_ context.Context, rubric, day string) (*Score, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	days := m.sorted(rubric)
	for i := len(days) - 1; i >= 0; i-- {
		if days[i] < day {
			s := m.days[rubric][days[i]]
			return &s, nil
		}
	}
	return nil, nil
}

// Days are the scores from since, oldest first.
func (m *Memory) Days(_ context.Context, rubric, since string) ([]Score, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Score{}
	for _, d := range m.sorted(rubric) {
		if d >= since {
			out = append(out, m.days[rubric][d])
		}
	}
	return out, nil
}
