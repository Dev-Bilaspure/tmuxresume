package closed

import (
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

// Item is a window, or a pane of a window that is still open, that was
// closed in a running session.
type Item struct {
	Session  string
	Instance string
	Window   snapshot.Window
	Pane     int // index in Window.Panes, or -1 for the whole window
	At       time.Time
}

func (it Item) ID() string {
	if it.Pane < 0 {
		return it.Window.ID
	}
	return it.Window.Panes[it.Pane].ID
}

// Find lists what was closed in a running session, newest first, from its
// saved snapshots. tmux reuses ids, so only snapshots of this very instance
// of the session count.
func Find(session, instance string, saved []snapshot.Snapshot, open func(id string) bool) []Item {
	var items []Item
	seen := map[string]bool{}
	var at time.Time
	for _, s := range saved {
		if s.Instance == "" || s.Instance != instance {
			continue
		}
		for _, w := range s.Windows {
			switch {
			case w.ID == "":
			case !open(w.ID):
				if !seen[w.ID] {
					seen[w.ID] = true
					items = append(items, Item{Session: session, Instance: instance, Window: w, Pane: -1, At: at})
				}
			default:
				for i, p := range w.Panes {
					if p.ID != "" && !open(p.ID) && !seen[p.ID] {
						seen[p.ID] = true
						items = append(items, Item{Session: session, Instance: instance, Window: w, Pane: i, At: at})
					}
				}
			}
		}
		at = s.SavedAt
	}
	return items
}
