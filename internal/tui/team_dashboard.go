package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/minicodemonkey/chief/internal/loop"
)

// TeamDashboard manages the team view showing worker status and logs.
type TeamDashboard struct {
	width  int
	height int

	workers       []*loop.WorkerInstance
	selectedIndex int
	logViewers    map[string]*LogViewer
}

// NewTeamDashboard creates a new team dashboard.
func NewTeamDashboard() *TeamDashboard {
	return &TeamDashboard{
		logViewers: make(map[string]*LogViewer),
	}
}

// SetSize sets the dashboard dimensions.
func (t *TeamDashboard) SetSize(width, height int) {
	t.width = width
	t.height = height
}

// UpdateWorkers refreshes the worker list.
func (t *TeamDashboard) UpdateWorkers(workers []*loop.WorkerInstance) {
	t.workers = workers
	// Ensure log viewers exist for all workers
	for _, w := range workers {
		if _, ok := t.logViewers[w.Name]; !ok {
			t.logViewers[w.Name] = NewLogViewer()
		}
	}
}

// AddWorkerEvent routes an event to the correct worker's log viewer.
func (t *TeamDashboard) AddWorkerEvent(workerName string, event loop.Event) {
	if lv, ok := t.logViewers[workerName]; ok {
		lv.AddEvent(event)
	}
}

// SelectNext moves selection down.
func (t *TeamDashboard) SelectNext() {
	if t.selectedIndex < len(t.workers)-1 {
		t.selectedIndex++
	}
}

// SelectPrev moves selection up.
func (t *TeamDashboard) SelectPrev() {
	if t.selectedIndex > 0 {
		t.selectedIndex--
	}
}

// SelectByIndex selects a worker by index.
func (t *TeamDashboard) SelectByIndex(index int) {
	if index >= 0 && index < len(t.workers) {
		t.selectedIndex = index
	}
}

// SelectedWorker returns the currently selected worker.
func (t *TeamDashboard) SelectedWorker() *loop.WorkerInstance {
	if t.selectedIndex >= 0 && t.selectedIndex < len(t.workers) {
		return t.workers[t.selectedIndex]
	}
	return nil
}

// SelectedLogViewer returns the log viewer for the selected worker.
func (t *TeamDashboard) SelectedLogViewer() *LogViewer {
	w := t.SelectedWorker()
	if w == nil {
		return nil
	}
	return t.logViewers[w.Name]
}

// ScrollUp scrolls the selected worker's log up.
func (t *TeamDashboard) ScrollUp() {
	if lv := t.SelectedLogViewer(); lv != nil {
		lv.ScrollUp()
	}
}

// ScrollDown scrolls the selected worker's log down.
func (t *TeamDashboard) ScrollDown() {
	if lv := t.SelectedLogViewer(); lv != nil {
		lv.ScrollDown()
	}
}

// PageUp scrolls the selected worker's log up by a page.
func (t *TeamDashboard) PageUp() {
	if lv := t.SelectedLogViewer(); lv != nil {
		lv.PageUp()
	}
}

// PageDown scrolls the selected worker's log down by a page.
func (t *TeamDashboard) PageDown() {
	if lv := t.SelectedLogViewer(); lv != nil {
		lv.PageDown()
	}
}

// Render renders the team dashboard.
func (t *TeamDashboard) Render() string {
	if len(t.workers) == 0 {
		return lipgloss.NewStyle().Foreground(MutedColor).Render("No workers started yet")
	}

	// Left panel: worker list (30% width)
	// Right panel: selected worker's log (70% width)
	leftWidth := (t.width * 30 / 100) - 2
	rightWidth := t.width - leftWidth - 4
	contentHeight := t.height

	leftPanel := t.renderWorkerList(leftWidth, contentHeight)
	rightPanel := t.renderWorkerLog(rightWidth, contentHeight)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, rightPanel)
}

// renderWorkerList renders the left panel with worker status.
func (t *TeamDashboard) renderWorkerList(width, height int) string {
	var content strings.Builder

	title := PanelTitleStyle.Render("Workers")
	content.WriteString(title)
	content.WriteString("\n")
	content.WriteString(DividerStyle.Render(strings.Repeat("─", width-2)))
	content.WriteString("\n")

	for i, w := range t.workers {
		icon := t.workerIcon(w.State)

		// Show worker number and assigned story count
		storyCount := len(w.Assignment.StoryIDs)
		label := fmt.Sprintf("%s W%d (%d stories)", icon, i, storyCount)

		// Show assigned story IDs
		storyIDs := strings.Join(w.Assignment.StoryIDs, ", ")
		if len(storyIDs) > width-6 {
			storyIDs = storyIDs[:width-9] + "..."
		}

		line := label
		if i == t.selectedIndex {
			lineWidth := lipgloss.Width(line)
			targetWidth := width - 2
			if lineWidth < targetWidth {
				line = line + strings.Repeat(" ", targetWidth-lineWidth)
			}
			line = selectedStyle.Render(line)
		}

		content.WriteString(line)
		content.WriteString("\n")

		// Show story IDs on next line (indented)
		if storyIDs != "" {
			idLine := fmt.Sprintf("  %s", storyIDs)
			if i == t.selectedIndex {
				idLine = lipgloss.NewStyle().Foreground(PrimaryColor).Render(idLine)
			} else {
				idLine = lipgloss.NewStyle().Foreground(MutedColor).Render(idLine)
			}
			content.WriteString(idLine)
			content.WriteString("\n")
		}
	}

	// Progress bar at bottom
	content.WriteString("\n")
	content.WriteString(DividerStyle.Render(strings.Repeat("─", width-2)))
	content.WriteString("\n")
	content.WriteString(t.renderTeamProgress(width - 4))

	return panelStyle.Width(width).Height(height).Render(content.String())
}

// renderWorkerLog renders the right panel with the selected worker's log.
func (t *TeamDashboard) renderWorkerLog(width, height int) string {
	w := t.SelectedWorker()
	if w == nil {
		return panelStyle.Width(width).Height(height).Render(
			lipgloss.NewStyle().Foreground(MutedColor).Render("Select a worker"),
		)
	}

	var header strings.Builder
	stateStyle := t.workerStateStyle(w.State)
	header.WriteString(PanelTitleStyle.Render(fmt.Sprintf("Worker %d", t.selectedIndex)))
	header.WriteString("  ")
	header.WriteString(stateStyle.Render(fmt.Sprintf("[%s]", w.State.String())))
	if w.Branch != "" {
		header.WriteString("  ")
		header.WriteString(SubtitleStyle.Render(w.Branch))
	}
	header.WriteString("\n")
	header.WriteString(DividerStyle.Render(strings.Repeat("─", width-2)))
	header.WriteString("\n")

	// Log content
	lv := t.logViewers[w.Name]
	if lv != nil {
		lv.SetSize(width-2, height-4) // Account for header
		logContent := lv.Render()
		return panelStyle.Width(width).Height(height).Render(
			header.String() + logContent,
		)
	}

	return panelStyle.Width(width).Height(height).Render(
		header.String() + lipgloss.NewStyle().Foreground(MutedColor).Render("No output yet"),
	)
}

// renderTeamProgress renders an aggregate progress bar.
func (t *TeamDashboard) renderTeamProgress(width int) string {
	completed := 0
	total := 0
	for _, w := range t.workers {
		total++
		if w.State == loop.WorkerStateComplete {
			completed++
		}
	}

	if total == 0 {
		return ""
	}

	percentage := float64(completed) / float64(total) * 100.0
	barWidth := width - 15
	if barWidth < 10 {
		barWidth = 10
	}

	filledWidth := int(float64(barWidth) * percentage / 100.0)
	emptyWidth := barWidth - filledWidth

	bar := progressBarFillStyle.Render(strings.Repeat("█", filledWidth)) +
		progressBarEmptyStyle.Render(strings.Repeat("░", emptyWidth))

	return fmt.Sprintf("%s %3.0f%% %d/%d", bar, percentage, completed, total)
}

// workerIcon returns the status icon for a worker state.
func (t *TeamDashboard) workerIcon(state loop.WorkerState) string {
	switch state {
	case loop.WorkerStateComplete:
		return statusPassedStyle.Render(IconPassed)
	case loop.WorkerStateRunning:
		return statusInProgressStyle.Render(IconInProgress)
	case loop.WorkerStateError:
		return statusFailedStyle.Render(IconFailed)
	default:
		return statusPendingStyle.Render(IconPending)
	}
}

// workerStateStyle returns the style for a worker state label.
func (t *TeamDashboard) workerStateStyle(state loop.WorkerState) lipgloss.Style {
	switch state {
	case loop.WorkerStateComplete:
		return StateCompleteStyle
	case loop.WorkerStateRunning:
		return StateRunningStyle
	case loop.WorkerStateError:
		return StateErrorStyle
	default:
		return StateReadyStyle
	}
}
