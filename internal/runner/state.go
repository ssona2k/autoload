package runner

// Task is one TASK / RUNNING HANDLER entry with its merged result.
type Task struct {
	Name    string
	Role    string
	Handler bool
	Status  Status
	Msgs    []string
	Results int
}

// State accumulates events of one ansible-playbook run.
type State struct {
	Play   string
	Tasks  []*Task
	Recaps []Recap
}

func NewState() *State { return &State{} }

// Current is the task that results are currently being reported for.
func (s *State) Current() *Task {
	if len(s.Tasks) == 0 {
		return nil
	}
	return s.Tasks[len(s.Tasks)-1]
}

func (s *State) Apply(e Event) {
	switch e.Kind {
	case KindPlay:
		s.settle()
		s.Play = e.Name
	case KindTask:
		s.settle()
		s.Tasks = append(s.Tasks, &Task{Name: e.Name, Role: e.Role, Handler: e.Handler, Status: Running})
	case KindResult:
		t := s.Current()
		if t == nil {
			return
		}
		t.Results++
		if t.Status == Running || e.Status > t.Status {
			t.Status = e.Status
		}
		if e.Msg != "" {
			t.Msgs = append(t.Msgs, e.Msg)
		}
	case KindMsg:
		if t := s.Current(); t != nil {
			t.Msgs = append(t.Msgs, e.Msg)
		}
	case KindRecap:
		s.settle()
		s.Recaps = append(s.Recaps, e.Recap)
	}
}

// settle closes a task that never reported a host result (e.g. no hosts left).
func (s *State) settle() {
	if t := s.Current(); t != nil && t.Status == Running && t.Results == 0 {
		t.Status = Skipped
	}
}

// Counts returns total, changed and failed task counts.
func (s *State) Counts() (total, changed, failed int) {
	for _, t := range s.Tasks {
		total++
		switch t.Status {
		case Changed:
			changed++
		case Failed:
			failed++
		}
	}
	return
}

// Filter returns tasks with one of the given statuses, in run order.
func (s *State) Filter(statuses ...Status) []*Task {
	var out []*Task
	for _, t := range s.Tasks {
		for _, st := range statuses {
			if t.Status == st {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// Idempotent reports whether the run finished with changed=0 and no
// failures on every host in PLAY RECAP.
func (s *State) Idempotent() bool {
	if len(s.Recaps) == 0 {
		return false
	}
	for _, r := range s.Recaps {
		if r.Changed != 0 || r.Failed != 0 || r.Unreachable != 0 {
			return false
		}
	}
	return true
}

// Failed reports whether any host failed or was unreachable.
func (s *State) Failed() bool {
	for _, r := range s.Recaps {
		if r.Failed != 0 || r.Unreachable != 0 {
			return true
		}
	}
	return false
}
