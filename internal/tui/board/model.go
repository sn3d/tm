package board

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/tui"
)

// LoadFunc returns the tasks that the board shows. The board calls it at
// start and after each change, so it must apply the filters itself.
// An error shows in the footer and the board keeps running.
type LoadFunc func() ([]client.Task, error)

// MoveFunc sets a new state on a task. After success the board reloads.
// An error shows in the footer.
type MoveFunc func(id client.TaskID, to client.TaskState) error

// LoadDetailFunc returns a task with its comments and direct child tasks.
// The detail view calls it again after each change.
type LoadDetailFunc func(id client.TaskID) (TaskDetail, error)

// CommentFunc adds a comment to a task.
type CommentFunc func(id client.TaskID, body string) error

// ArchiveFunc archives a task and its descendants, as `tm archive` does.
// It returns the number of archived descendants, which the footer shows.
type ArchiveFunc func(id client.TaskID) (cascaded int, err error)

// EditTaskFunc opens the task in $EDITOR and saves the result. It returns
// a tea.Cmd, so that the TUI can stop while the editor runs. The Cmd must
// send TaskEditedMsg on success and ErrorMsg on failure.
type EditTaskFunc func(id client.TaskID) tea.Cmd

// TaskDetail is the data for the detail view.
type TaskDetail struct {
	Task     client.Task
	Comments []client.Comment
	Subtasks []client.Task
}

// viewMode selects the keys and the screen. Help is not a mode, because it
// can open on top of each mode.
type viewMode int

const (
	viewBoard viewMode = iota
	viewDetail
	viewCommentInput
)

// Model is the BubbleTea model for `tm board`. Create it with NewModel.
type Model struct {
	resolver   *tui.Resolver
	load       LoadFunc
	move       MoveFunc
	loadDetail LoadDetailFunc
	addComment CommentFunc
	editTask   EditTaskFunc
	archive    ArchiveFunc

	width, height int // zero until the first WindowSizeMsg

	tasks   []client.Task
	grouped [][]client.Task // tasks per column, rebuilt on each reload

	colIdx, rowIdx int // focused column and card

	// scrollOff[i] is the first visible card in column i.
	scrollOff []int

	mode viewMode

	detail       TaskDetail // valid in viewDetail and viewCommentInput
	detailScroll int

	// commentInput is a zero value until the first `c` key. Do not call
	// Reset on the zero value: it panics.
	commentInput textarea.Model

	// showHelp blocks all keys except the keys that close help.
	showHelp bool

	// status is the footer message: an error or the last action. A load
	// of tasks or of the detail clears it.
	status string
}

// NewModel returns the start model. load and move must not be nil.
// loadDetail, addComment, editTask and archive can be nil; then the board
// ignores their keys. A nil loadDetail turns off the detail view.
func NewModel(
	resolver *tui.Resolver,
	load LoadFunc,
	move MoveFunc,
	loadDetail LoadDetailFunc,
	addComment CommentFunc,
	editTask EditTaskFunc,
	archive ArchiveFunc,
) Model {
	return Model{
		resolver:   resolver,
		load:       load,
		move:       move,
		loadDetail: loadDetail,
		addComment: addComment,
		editTask:   editTask,
		archive:    archive,
	}
}

// keyBinding pairs keys with their help text for the help modal. Update and
// renderFooter do not read it, so a new key must be added there too.
type keyBinding struct {
	keys []string
	help string
}

// boardKeys lists the board view keys. The first key in each entry is the
// main name; the others are aliases.
var boardKeys = []keyBinding{
	{keys: []string{"←", "h"}, help: "focus previous column"},
	{keys: []string{"→", "l"}, help: "focus next column"},
	{keys: []string{"↑", "k"}, help: "select card above"},
	{keys: []string{"↓", "j"}, help: "select card below"},
	{keys: []string{"enter"}, help: "open task details"},
	{keys: []string{"shift+L"}, help: "move card to next column"},
	{keys: []string{"shift+H"}, help: "move card to previous column"},
	{keys: []string{"a"}, help: "archive card (cascades to descendants)"},
	{keys: []string{"r"}, help: "reload"},
	{keys: []string{"?"}, help: "toggle this help"},
	{keys: []string{"q", "ctrl+c"}, help: "quit"},
}

// detailKeys lists the detail view keys.
var detailKeys = []keyBinding{
	{keys: []string{"←", "esc"}, help: "back to board"},
	{keys: []string{"↑", "k"}, help: "scroll up"},
	{keys: []string{"↓", "j"}, help: "scroll down"},
	{keys: []string{"c"}, help: "add a comment"},
	{keys: []string{"e"}, help: "edit task in $EDITOR"},
	{keys: []string{"shift+L"}, help: "move task to next column"},
	{keys: []string{"shift+H"}, help: "move task to previous column"},
	{keys: []string{"a"}, help: "archive task (cascades to descendants)"},
	{keys: []string{"r"}, help: "reload"},
	{keys: []string{"?"}, help: "toggle this help"},
	{keys: []string{"q", "ctrl+c"}, help: "quit"},
}

// commentInputKeys lists the comment modal keys.
var commentInputKeys = []keyBinding{
	{keys: []string{"ctrl+s", "ctrl+enter"}, help: "submit comment"},
	{keys: []string{"esc"}, help: "discard and return"},
}

// Messages bring the results of async commands back into Update.

type tasksLoadedMsg struct {
	tasks []client.Task
}

type errMsg struct{ err error }

type cardMovedMsg struct{}

type detailLoadedMsg struct {
	detail TaskDetail
}

type commentSubmittedMsg struct{}

type taskArchivedMsg struct{ cascaded int }

// ErrorMsg carries an error from a caller command, for example the
// EditTaskFunc command. The footer shows it.
type ErrorMsg struct{ Err error }

// TaskEditedMsg tells the board that EditTaskFunc saved the task.
type TaskEditedMsg struct{}

// Init starts the first task load.
func (m Model) Init() tea.Cmd {
	return loadCmd(m.load)
}

func loadCmd(load LoadFunc) tea.Cmd {
	return func() tea.Msg {
		tasks, err := load()
		if err != nil {
			return errMsg{err}
		}
		return tasksLoadedMsg{tasks}
	}
}

func moveCmd(move MoveFunc, id client.TaskID, to client.TaskState) tea.Cmd {
	return func() tea.Msg {
		if err := move(id, to); err != nil {
			return errMsg{err}
		}
		return cardMovedMsg{}
	}
}

func loadDetailCmd(load LoadDetailFunc, id client.TaskID) tea.Cmd {
	return func() tea.Msg {
		d, err := load(id)
		if err != nil {
			return errMsg{err}
		}
		return detailLoadedMsg{detail: d}
	}
}

func commentCmd(post CommentFunc, id client.TaskID, body string) tea.Cmd {
	return func() tea.Msg {
		if err := post(id, body); err != nil {
			return errMsg{err}
		}
		return commentSubmittedMsg{}
	}
}

func archiveCmd(archive ArchiveFunc, id client.TaskID) tea.Cmd {
	return func() tea.Msg {
		cascaded, err := archive(id)
		if err != nil {
			return errMsg{err}
		}
		return taskArchivedMsg{cascaded: cascaded}
	}
}

// Update handles messages for all modes. It sends a key to the handler of
// the current mode.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if m.commentInput.Focused() {
			m.commentInput.SetWidth(commentTextareaWidth(m.width))
		}
		// A resize changes the capacity, so keep the selection visible.
		m.syncScroll()
		return m, nil

	case tasksLoadedMsg:
		m.tasks = msg.tasks
		m.grouped = groupByColumn(msg.tasks)
		if m.scrollOff == nil {
			m.scrollOff = make([]int, len(columns))
		}
		m.status = ""
		m.clampSelection()
		m.syncScroll()
		return m, nil

	case cardMovedMsg:
		m.status = "moved"
		// The detail view must also show the new state.
		if m.mode == viewDetail || m.mode == viewCommentInput {
			return m, tea.Batch(loadCmd(m.load), loadDetailCmd(m.loadDetail, m.detail.Task.ID))
		}
		return m, loadCmd(m.load)

	case detailLoadedMsg:
		m.detail = msg.detail
		m.status = ""
		return m, nil

	case commentSubmittedMsg:
		m.mode = viewDetail
		m.commentInput.Reset()
		m.commentInput.Blur()
		m.status = "comment added"
		return m, loadDetailCmd(m.loadDetail, m.detail.Task.ID)

	case TaskEditedMsg:
		m.status = "task updated"
		return m, loadDetailCmd(m.loadDetail, m.detail.Task.ID)

	case taskArchivedMsg:
		// Go back to the board, because the next reload hides the task.
		if msg.cascaded > 0 {
			m.status = fmt.Sprintf("archived (+ %d descendants)", msg.cascaded)
		} else {
			m.status = "archived"
		}
		// Only this mode has a real textarea; Reset on the zero value panics.
		if m.mode == viewCommentInput {
			m.commentInput.Reset()
			m.commentInput.Blur()
		}
		m.mode = viewBoard
		m.detail = TaskDetail{}
		m.detailScroll = 0
		return m, loadCmd(m.load)

	case errMsg:
		m.status = msg.err.Error()
		return m, nil

	case ErrorMsg:
		m.status = msg.Err.Error()
		return m, nil

	case tea.KeyMsg:
		// While help is open, only the close keys work.
		if m.showHelp {
			switch msg.String() {
			case "?", "esc", "q":
				m.showHelp = false
			}
			return m, nil
		}
		switch m.mode {
		case viewBoard:
			return m.updateBoard(msg)
		case viewDetail:
			return m.updateDetail(msg)
		case viewCommentInput:
			return m.updateCommentInput(msg)
		}
	}
	return m, nil
}

func (m Model) updateBoard(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "?":
		m.showHelp = true
		return m, nil
	case "r":
		return m, loadCmd(m.load)
	case "left", "h":
		m.focusColumn(-1)
		return m, nil
	case "right", "l":
		m.focusColumn(+1)
		return m, nil
	case "up", "k":
		m.focusRow(m.rowIdx - 1)
		return m, nil
	case "down", "j":
		m.focusRow(m.rowIdx + 1)
		return m, nil
	case "L":
		return m.moveSelected(+1)
	case "H":
		return m.moveSelected(-1)
	case "a":
		sel, ok := m.selected()
		if !ok || m.archive == nil {
			return m, nil
		}
		return m, archiveCmd(m.archive, sel.ID)
	case "enter":
		sel, ok := m.selected()
		if !ok || m.loadDetail == nil {
			return m, nil
		}
		m.mode = viewDetail
		m.detail = TaskDetail{Task: sel}
		m.detailScroll = 0
		return m, loadDetailCmd(m.loadDetail, sel.ID)
	}
	return m, nil
}

func (m Model) updateDetail(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "?":
		m.showHelp = true
		return m, nil
	case "esc", "left", "h":
		m.mode = viewBoard
		m.detail = TaskDetail{}
		m.detailScroll = 0
		return m, nil
	case "r":
		return m, loadDetailCmd(m.loadDetail, m.detail.Task.ID)
	case "up", "k":
		if m.detailScroll > 0 {
			m.detailScroll--
		}
		return m, nil
	case "down", "j":
		m.detailScroll++
		return m, nil
	case "c":
		if m.addComment == nil {
			return m, nil
		}
		m.mode = viewCommentInput
		m.commentInput = newCommentTextarea(commentTextareaWidth(m.width))
		return m, textarea.Blink
	case "e":
		if m.editTask == nil {
			return m, nil
		}
		return m, m.editTask(m.detail.Task.ID)
	case "L":
		return m.moveDetail(+1)
	case "H":
		return m.moveDetail(-1)
	case "a":
		if m.archive == nil || m.detail.Task.ID.IsZero() {
			return m, nil
		}
		return m, archiveCmd(m.archive, m.detail.Task.ID)
	}
	return m, nil
}

// updateCommentInput sends all keys to the textarea, except submit and esc.
func (m Model) updateCommentInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = viewDetail
		m.commentInput.Reset()
		m.commentInput.Blur()
		return m, nil
	case "ctrl+s", "ctrl+enter":
		body := strings.TrimSpace(m.commentInput.Value())
		if body == "" {
			m.status = "empty comment — type something or esc to cancel"
			return m, nil
		}
		return m, commentCmd(m.addComment, m.detail.Task.ID, body)
	}
	var cmd tea.Cmd
	m.commentInput, cmd = m.commentInput.Update(msg)
	return m, cmd
}

// moveDetail is moveSelected for the task in the detail view.
func (m Model) moveDetail(dir int) (tea.Model, tea.Cmd) {
	t := m.detail.Task
	if t.ID.IsZero() {
		return m, nil
	}
	from := -1
	for i, col := range columns {
		for _, s := range col.States {
			if s == t.State {
				from = i
				break
			}
		}
	}
	if from < 0 {
		return m, nil
	}
	target := from + dir
	if target < 0 || target >= len(columns) {
		m.status = "already at edge"
		return m, nil
	}
	return m, moveCmd(m.move, t.ID, columns[target].Header)
}

// focusColumn moves focus one column in the direction of step. It skips
// empty columns. If all columns in that direction are empty, focus stays.
func (m *Model) focusColumn(step int) {
	if step == 0 {
		return
	}
	dir := 1
	if step < 0 {
		dir = -1
	}
	idx := m.colIdx + dir
	for idx >= 0 && idx < len(columns) {
		if len(m.grouped[idx]) > 0 {
			m.colIdx = idx
			if m.rowIdx >= len(m.grouped[m.colIdx]) {
				m.rowIdx = max(0, len(m.grouped[m.colIdx])-1)
			}
			m.syncScroll()
			return
		}
		idx += dir
	}
}

// focusRow selects card idx in the current column. It clamps idx and does
// not wrap.
func (m *Model) focusRow(idx int) {
	cards := m.grouped[m.colIdx]
	if len(cards) == 0 {
		m.rowIdx = 0
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cards) {
		idx = len(cards) - 1
	}
	m.rowIdx = idx
	m.syncScroll()
}

// syncScroll keeps all scroll offsets in range and moves the focused
// column's window so the selected card is visible.
func (m *Model) syncScroll() {
	if m.scrollOff == nil {
		m.scrollOff = make([]int, len(columns))
	}
	// A WindowSizeMsg can come before the first load, when grouped is
	// still empty.
	if len(m.grouped) != len(m.scrollOff) {
		return
	}
	capacity := visibleCardCapacity(m.height)
	for i := range m.scrollOff {
		maxOff := len(m.grouped[i]) - capacity
		if maxOff < 0 {
			maxOff = 0
		}
		if m.scrollOff[i] > maxOff {
			m.scrollOff[i] = maxOff
		}
		if m.scrollOff[i] < 0 {
			m.scrollOff[i] = 0
		}
	}
	off := m.scrollOff[m.colIdx]
	if m.rowIdx < off {
		off = m.rowIdx
	} else if m.rowIdx >= off+capacity {
		off = m.rowIdx - capacity + 1
	}
	m.scrollOff[m.colIdx] = off
}

// clampSelection keeps the focus valid after a reload. If the focused
// column is empty, it looks right first, then left, for a column with cards.
func (m *Model) clampSelection() {
	if m.colIdx < 0 || m.colIdx >= len(m.grouped) {
		m.colIdx = 0
	}
	if len(m.grouped[m.colIdx]) == 0 {
		for i := m.colIdx + 1; i < len(m.grouped); i++ {
			if len(m.grouped[i]) > 0 {
				m.colIdx = i
				m.rowIdx = 0
				return
			}
		}
		for i := m.colIdx - 1; i >= 0; i-- {
			if len(m.grouped[i]) > 0 {
				m.colIdx = i
				m.rowIdx = 0
				return
			}
		}
		m.rowIdx = 0
		return
	}
	if m.rowIdx >= len(m.grouped[m.colIdx]) {
		m.rowIdx = max(0, len(m.grouped[m.colIdx])-1)
	}
}

// moveSelected moves the focused card one column right (dir=+1) or left
// (dir=-1). The card gets the Header state of the new column.
func (m Model) moveSelected(dir int) (tea.Model, tea.Cmd) {
	sel, ok := m.selected()
	if !ok {
		return m, nil
	}
	target := m.colIdx + dir
	if target < 0 || target >= len(columns) {
		m.status = "already at edge"
		return m, nil
	}
	to := columns[target].Header
	return m, moveCmd(m.move, sel.ID, to)
}

func (m Model) selected() (client.Task, bool) {
	if m.colIdx >= len(m.grouped) {
		return client.Task{}, false
	}
	cards := m.grouped[m.colIdx]
	if m.rowIdx >= len(cards) {
		return client.Task{}, false
	}
	return cards[m.rowIdx], true
}

// View renders the screen for the current mode. Help and the comment modal
// replace the whole screen with a centered panel.
func (m Model) View() string {
	width := m.width
	if width <= 0 {
		width = 112 // 4 columns × 28, before the first WindowSizeMsg
	}
	height := m.height
	if height <= 0 {
		height = 30
	}

	var frame string
	switch m.mode {
	case viewBoard, viewCommentInput:
		// The comment modal belongs to the detail view.
		if m.mode == viewCommentInput {
			frame = renderDetail(m.detail, m.resolver, width, height, m.detailScroll) + "\n" + m.renderFooter()
		} else {
			var selectedID client.TaskID
			if sel, ok := m.selected(); ok {
				selectedID = sel.ID
			}
			frame = render(m.tasks, m.resolver, width, height, selectedID, m.scrollOff) + "\n" + m.renderFooter()
		}
	case viewDetail:
		frame = renderDetail(m.detail, m.resolver, width, height, m.detailScroll) + "\n" + m.renderFooter()
	}

	if m.showHelp {
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center,
			renderHelpModal(m.helpKeys()), lipgloss.WithWhitespaceChars(" "))
	}
	if m.mode == viewCommentInput {
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center,
			renderCommentModal(m.commentInput.View()), lipgloss.WithWhitespaceChars(" "))
	}
	return frame
}

// helpKeys returns the keys of the current mode.
func (m Model) helpKeys() []keyBinding {
	switch m.mode {
	case viewDetail:
		return detailKeys
	case viewCommentInput:
		return commentInputKeys
	default:
		return boardKeys
	}
}

func (m Model) renderFooter() string {
	var hint string
	switch m.mode {
	case viewBoard:
		hint = "←→/hl columns · ↑↓/jk rows · enter detail · shift+L/H move · a archive · r reload · ? help · q quit"
	case viewDetail:
		hint = "←/esc back · ↑↓ scroll · c comment · e edit · shift+L/H move · a archive · r reload · ? help · q quit"
	case viewCommentInput:
		hint = "ctrl+s submit · esc cancel"
	}
	keys := dimStyle.Render(hint)
	if m.status == "" {
		return keys
	}
	return keys + "\n" + lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Render(m.status)
}

// renderHelpModal draws the help panel for keys.
func renderHelpModal(keys []keyBinding) string {
	var rows []string
	for _, kb := range keys {
		rows = append(rows, fmt.Sprintf("%-18s  %s", strings.Join(kb.keys, " / "), kb.help))
	}
	body := strings.Join(rows, "\n")
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("8")).
		Padding(1, 2).
		Render(titleStyle.Render("tm board — keys") + "\n\n" + body)
}

// ErrNoSelection reports an action that needs a selected card when no card
// is selected. Nothing returns it now.
var ErrNoSelection = errors.New("no card selected")
