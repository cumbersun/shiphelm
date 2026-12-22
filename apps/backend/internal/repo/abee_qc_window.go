package repo

import "time"

// ValidAbeeQCCollectionWindow is the shared collection-window contract for
// bounded test scheduling and its durable queues. It does not change the
// independent review buffer or the formal daily scheduling policy.
func ValidAbeeQCCollectionWindow(window time.Duration) bool {
	return window == 5*time.Minute || window == 10*time.Minute || window == 20*time.Minute
}
