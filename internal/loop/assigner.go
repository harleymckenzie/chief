package loop

import (
	"fmt"
	"sort"
	"strings"

	"github.com/minicodemonkey/chief/internal/prd"
)

// StoryAssignment holds the stories assigned to a single parallel worker.
type StoryAssignment struct {
	StoryIDs []string       // IDs of stories assigned to this worker
	Stories  []prd.UserStory // Full story objects for prompt generation
}

// PartitionStories distributes incomplete stories across numWorkers using
// round-robin assignment. In-progress stories are sorted to the front.
// Returns nil if numWorkers <= 0, an empty slice if there are no incomplete
// stories, and otherwise one StoryAssignment per worker that received stories.
func PartitionStories(p *prd.PRD, numWorkers int) []StoryAssignment {
	if numWorkers <= 0 {
		return nil
	}

	// Collect all incomplete stories.
	var incomplete []prd.UserStory
	for _, story := range p.UserStories {
		if !story.Passes {
			incomplete = append(incomplete, story)
		}
	}

	if len(incomplete) == 0 {
		return []StoryAssignment{}
	}

	// Sort: in-progress first, then by priority ascending (lower number = higher priority).
	sort.SliceStable(incomplete, func(i, j int) bool {
		si, sj := incomplete[i], incomplete[j]
		if si.InProgress != sj.InProgress {
			return si.InProgress // in-progress comes first
		}
		return si.Priority < sj.Priority
	})

	// Determine how many workers actually get stories.
	activeWorkers := numWorkers
	if len(incomplete) < numWorkers {
		activeWorkers = len(incomplete)
	}

	assignments := make([]StoryAssignment, activeWorkers)

	// Round-robin distribute.
	for i, story := range incomplete {
		bucket := i % activeWorkers
		assignments[bucket].StoryIDs = append(assignments[bucket].StoryIDs, story.ID)
		assignments[bucket].Stories = append(assignments[bucket].Stories, story)
	}

	return assignments
}

// FormatStoryDescriptions formats the stories in the given StoryAssignment
// into a human-readable text block suitable for embedding in a prompt.
func FormatStoryDescriptions(assignment StoryAssignment) string {
	var sb strings.Builder

	for idx, story := range assignment.Stories {
		if idx > 0 {
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "### Story: %s - %s\n", story.ID, story.Title)
		fmt.Fprintf(&sb, "Priority: %d\n", story.Priority)
		fmt.Fprintf(&sb, "Description: %s\n", story.Description)
		sb.WriteString("Acceptance Criteria:\n")
		for _, criterion := range story.AcceptanceCriteria {
			fmt.Fprintf(&sb, "- %s\n", criterion)
		}
	}

	return sb.String()
}
