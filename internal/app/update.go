package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/vimkey"
)

// neighbours says which pane lies in each direction. A missing entry means
// there is nothing that way.
var neighbours = map[Pane]map[keymap.Action]Pane{
	Sidebar: {keymap.FocusRight: Query},
	Query:   {keymap.FocusLeft: Sidebar, keymap.FocusDown: Results},
	Results: {keymap.FocusLeft: Sidebar, keymap.FocusUp: Query},
}

// splitDirections names the moves the way Neovim reports its splits.
var splitDirections = map[keymap.Action]string{
	keymap.FocusLeft:  "h",
	keymap.FocusDown:  "j",
	keymap.FocusUp:    "k",
	keymap.FocusRight: "l",
}

// commandModes are the Neovim modes in which ctrl+w is a window command. In
// all others it belongs to the text being typed. The empty mode is Neovim still
// starting up, which a big config can make slow.
var commandModes = []string{"", "normal", "visual"}

const silentNotice = "Neovim doesn't answer. ctrl+q quits without it."

// openCommandLine works from any mode: it returns to normal mode first.
const openCommandLine = `<C-\><C-n>:`

// Update returns the next state and the effects to run. It is pure: state is
// passed by value, so the caller's copy never changes.
func Update(before State, event Event) (State, []Effect) {
	state, effects := handle(before, event)
	exiting := slices.ContainsFunc(effects, func(e Effect) bool { return e == Effect(Exit{}) })
	remembered := remember(before, state, exiting)
	state = noteTables(before, state, remembered)
	effects = append(remembered, effects...)
	state.Exited = state.Exited || exiting
	if state.Search.Open && state.Focus != state.Search.Pane {
		state.Search.Open = false // it has nothing to move any more
	}
	state, sizing := fitEditor(fitChoice(state))
	_, ticked := event.(Ticked)
	state, ticking := fitWaits(fitSidebar(fitRecord(fitResults(state))), ticked)
	return state, slices.Concat(effects, sizing, ticking)
}

func handle(state State, event Event) (State, []Effect) {
	if state.Exited {
		return state, nil
	}
	switch event := event.(type) {
	case Resized:
		state.Width, state.Height = event.Width, event.Height
	case KeyPressed:
		return pressKey(state, event)
	case Pasted:
		switch {
		case state.Keys, Asking(state), state.Saving.Exists:
		case state.Saving.Open:
			return typeName(state, event.Text), nil
		case state.Search.Open:
			return typeSearch(state, event.Text), nil
		case Filtering(state):
			return typeFilter(state, event.Text), nil
		case editorHasFocus(state):
			return state, []Effect{PasteText(event)}
		case KeyContext(state) == keymap.Prompt:
			return pastePassword(state, event.Text), nil
		}
	case EditorRedrew:
		if state.Editor.Status == EditorRunning { // a late frame may follow the exit
			state.Editor.Screen = state.Editor.Screen.Apply(event.Changes)
		}
	case EditorSplitsChanged:
		state.Editor.Splits = event.Directions
	case ListRequested:
		return openList(state, event.List)
	case SaveRequested:
		return requestSave(state, event)
	case QueriesLoaded:
		return queriesLoaded(state, event), nil
	case QuerySaved:
		return querySaved(state, event)
	case QueryDeleted:
		return queryDeleted(state, event), nil
	case RecentLoaded:
		return recentLoaded(state, event), nil
	case HistoryLoaded:
		return historyLoaded(state, event), nil
	case NotRemembered:
		state.Notice = "Not in the history. " + event.Problem
	case SchemaLoaded:
		return schemaLoaded(state, event), nil
	case SchemaFailed:
		return schemaFailed(state, event), nil
	case Inspected:
		return inspected(state, event)
	case InspectionFailed:
		return inspectionFailed(state, event), nil
	case Explained:
		return explained(state, event), nil
	case ExplainFailed:
		return explainFailed(state, event)
	case Traced:
		return traced(state, event)
	case TraceFailed:
		return traceFailed(state, event)
	case CompletionRequested:
		return state, offerCompletions(state, event)
	case DescriptionRequested:
		return state, offerDescription(state, event)
	case EditorReading:
		state.Editor.Reading = event.Reading
	case DefinitionClosed: // back to where it was opened, unless the user has left
		if state.Focus == Query && state.Reader == Results && state.Detail.Open {
			return focus(state, Results), nil
		}
		if state.Focus == Query {
			return focus(state, Sidebar), nil
		}
	case RowsCounted:
		if event.Run == state.Run.ID {
			state.Run.Total = event.Rows
		}
		state.Behind = slices.Clone(state.Behind)
		for i := range state.Behind {
			if state.Behind[i].ID == event.Run {
				state.Behind[i].Total = event.Rows
			}
		}
		return countedInBatch(state, event), nil
	case FoldersListed:
		return foldersListed(state, event), nil
	case FileChecked:
		return fileChecked(state, event)
	case ExportFinished:
		return exportFinished(state, event), nil
	case ExportFailed:
		return exportFailed(state, event)
	case Ticked: // fitWaits counts them
		return exported(state, event), nil
	case Copied:
		return copied(state, event), nil
	case CopyFailed:
		state.Notice = "Not copied. " + event.Problem
	case EditorColorsChanged:
		state.Editor.Palette = event.Palette
	case PasswordFound:
		return passwordFound(state, event)
	case PasswordMissing:
		return passwordMissing(state, event), nil
	case ConnectionOpened:
		return connectionOpened(state, event)
	case ConnectionRefused:
		return connectionRefused(state, event)
	case CheckDue:
		return state, checkDue(state, event.ID)
	case SetupReady:
		return setupReady(state, event), nil
	case SetupEnded:
		return state, checkConnection(state, event.ID)
	case ConnectionChecked:
		return connectionChecked(state, event)
	case RetryDue:
		return retryDue(state, event.ID)
	case QueryRequested:
		return requestQuery(state, event)
	case QueryFinished:
		return queryFinished(state, event)
	case QueryFailed:
		return queryFailed(state, event)
	case Terminated:
		return state, []Effect{Exit{}}
	case EditorSilent:
		if state.Editor.Status == EditorRunning {
			state.Editor.Silent, state.Notice = true, silentNotice
		}
	case EditorAnswered:
		state.Editor.Silent = false
		if state.Notice == silentNotice {
			state.Notice = ""
		}
	case EditorExited:
		state.Editor.Silent = false
		if event.Problem == "" {
			state.Editor.Status, state.Editor.Problem = EditorStopped, ""
			return leave(state, Quitting)
		}
		state.Editor.Status, state.Editor.Problem = EditorStopped, event.Problem
	}
	return state, nil
}

// fitEditor keeps Neovim's size in step with the space of its pane, and
// starts Neovim once there is any. While its pane is out of sight Neovim keeps
// the size it had.
func fitEditor(state State) (State, []Effect) {
	size, visible := editorSize(state)
	if !visible || size == state.Editor.Size && state.Editor.Status != EditorIdle {
		return state, nil
	}
	switch state.Editor.Status {
	case EditorIdle:
		state.Editor.Status, state.Editor.Size = EditorRunning, size
		return state, append([]Effect{StartEditor{Size: size}}, openQueries(state)...)
	case EditorRunning:
		state.Editor.Size = size
		return state, []Effect{ResizeEditor{Size: size}}
	case EditorStopped:
	}
	return state, nil
}

func editorSize(state State) (Size, bool) {
	inside, visible := insideOf(state, Query)
	return Size{Width: inside.Width, Height: inside.Height}, visible && inside.Width > 0 && inside.Height > 0
}

func pressKey(state State, event KeyPressed) (State, []Effect) {
	key := event.Key
	state.Notice, state.Search.Lit = "", false
	if Asking(state) {
		action := keymap.Resolve(Bindings(state), answerContext(state), "", key).Action
		if action == "" { // when in doubt, no
			action = keymap.DeclineRun
		}
		return act(state, action)
	}
	if state.Saving.Open {
		return pressNaming(state, event)
	}
	if state.Search.Open {
		return pressSearch(state, event)
	}
	if Filtering(state) {
		return pressFilter(state, event)
	}
	if state.Keys { // the page covers everything, so the key is only for closing it
		state.Keys = false
		return state, nil
	}
	typed := []string{key}
	if state.PendingKeys != "" {
		typed = append(strings.Split(state.PendingKeys, " "), key)
	}
	context := KeyContext(state)
	match := keymap.Resolve(Bindings(state), context, state.PendingKeys, key)
	state.PendingKeys = match.Pending

	switch {
	case match.Pending != "":
		return state, nil
	case editorHasFocus(state) && forEditor(state, match.Action):
		return state, sendKeys(typed)
	case context == keymap.Prompt && match.Action == "":
		return typePassword(state, event.Text), nil
	}
	return act(state, match.Action)
}

// forEditor says whether Neovim gets the keys, though they may be bound.
func forEditor(state State, action keymap.Action) bool {
	return action == "" ||
		action == keymap.CancelQuery && !stoppable(state) && !trying(state.Connection) ||
		!state.Editor.Silent && slices.Contains(state.Editor.Splits, splitDirections[action])
}

// sendKeys passes keys on to Neovim, leaving out any it has no name for.
func sendKeys(typed []string) []Effect {
	var keys strings.Builder
	for _, key := range typed {
		keys.WriteString(vimkey.Notation(key))
	}
	if keys.Len() == 0 {
		return nil
	}
	return []Effect{SendKeys{Keys: keys.String()}}
}

func editorHasFocus(state State) bool {
	return state.Focus == Query && state.Editor.Status == EditorRunning
}

// KeyContext says which key bindings apply now.
func KeyContext(state State) keymap.Context {
	switch {
	case Asking(state):
		return answerContext(state)
	case state.Saving.Exists:
		return keymap.Replacing
	case state.Saving.Open && state.Saving.Query.Text != "":
		return keymap.Titling
	case state.Saving.Open:
		return keymap.Naming
	case state.Search.Open:
		return keymap.Searching
	case Filtering(state):
		return keymap.Filtering
	case state.Focus == Sidebar && state.Connection.Status == AskingPassword:
		return keymap.Prompt
	case state.Focus == Sidebar && state.Choice.Open:
		return keymap.Switching
	case state.Focus == Sidebar && ListsConnections(state):
		return keymap.List
	case state.Focus == Sidebar && state.Selected.Name != "":
		return groupOf(state.Selected).keys
	case state.Focus == Sidebar:
		return keymap.Branch
	case state.Focus == Results && InRecord(state):
		return keymap.Record
	case state.Focus == Results && state.Detail.Open && state.Detail.List != "":
		return lists[state.Detail.List].keys
	case state.Focus == Results && linked(state) != (db.Object{}):
		return keymap.Linked
	case state.Focus == Results && state.Detail.Open:
		return keymap.Detail
	case state.Focus == Results && state.Batch.Shown:
		return keymap.Overview
	case state.Focus == Results:
		if state.Run.active() {
			return keymap.Waiting
		}
		_, reason := jumpFrom(state)
		leads, above := reason == "" || mayRefer(state), state.Run.Title != "" || inBatch(state)
		switch {
		case leads && above:
			return keymap.Referring
		case leads:
			return keymap.Leading
		case above:
			return keymap.Looking
		}
		return keymap.Grid
	case state.Editor.Status != EditorRunning:
		return keymap.Stopped
	case state.Editor.Silent:
		return keymap.Stuck
	case slices.Contains(commandModes, state.Editor.Screen.Mode) && state.Editor.Reading:
		return keymap.Reading
	case slices.Contains(commandModes, state.Editor.Screen.Mode):
		return keymap.Query
	}
	return keymap.Typing
}

// stepBack leaves what covers something else.
func stepBack(state State) (State, []Effect) {
	switch {
	case state.Focus == Sidebar && state.Choice.Open:
		return keepConnection(state), nil
	case state.Focus == Results && InRecord(state):
		state.Record = Record{}
		return state, nil
	case state.Focus == Results && state.Detail.Open && state.Detail.Places != nil:
		return endFilter(state), nil
	}
	return closeDetail(state)
}

func act(state State, action keymap.Action) (State, []Effect) {
	switch action {
	case keymap.FocusLeft, keymap.FocusDown, keymap.FocusUp, keymap.FocusRight:
		if target, ok := neighbours[state.Focus][action]; ok {
			return focus(state, target), nil
		}
	case keymap.FocusPrevious:
		if state.Previous != "" {
			return focus(state, state.Previous), nil
		}
	case keymap.ToggleZoom:
		state.Zoomed = !state.Zoomed
	case keymap.HidePane:
		return focus(setHidden(state, state.Focus, true), Query), nil
	case keymap.OpenCommandLine:
		if state.Editor.Status == EditorRunning {
			return focus(state, Query), []Effect{SendKeys{Keys: openCommandLine}}
		}
	case keymap.RestartEditor:
		state.Editor = Editor{} // idle, so fitEditor starts it
	case keymap.SelectNext, keymap.SelectPrevious, keymap.SelectFirst, keymap.SelectLast,
		keymap.SelectPageDown, keymap.SelectPageUp:
		return moveSelection(state, action), nil
	case keymap.NextColumn, keymap.PreviousColumn, keymap.FirstColumn, keymap.LastColumn:
		return moveColumn(state, action), nil
	case keymap.CopyValue, keymap.CopyJSON, keymap.CopyCSV, keymap.CopyMarkdown, keymap.CopyAllJSON, keymap.CopyAllCSV, keymap.CopyAllMarkdown:
		return copyResults(state, action)
	case keymap.ExportJSON, keymap.ExportCSV:
		return askForName(state, exports[action]), nil
	case keymap.SaveFile:
		return checkName(state)
	case keymap.ReplaceFile:
		return finishNaming(state, true)
	case keymap.KeepFile:
		state.Saving.Exists = false
	case keymap.CancelSaving:
		state.Saving = Saving{}
	case keymap.CompleteFolder:
		return completeFolder(state)
	case keymap.EraseNext, keymap.EraseWord, keymap.EraseBefore,
		keymap.CursorLeft, keymap.CursorRight, keymap.CursorStart, keymap.CursorEnd:
		return editName(state, action), nil
	case keymap.CancelQuery:
		switch {
		case state.Run.active():
			return cancelQuery(state)
		case state.Planning.Active:
			return stopPlanning(state)
		case state.Exporting.Active:
			return state, []Effect{CancelExport{ID: state.Exporting.ID}}
		case state.Tracing.Active:
			return state, []Effect{CancelTrace{ID: state.Tracing.ID}}
		}
		return giveUp(state)
	case keymap.ConfirmRun:
		return confirm(state)
	case keymap.DeclineRun:
		return decline(state), nil
	case keymap.RunStatement, keymap.ExplainStatement, keymap.MeasureStatement, keymap.CloseTab: // Neovim acts on these
	case keymap.ShowKeys:
		state.Keys = true
	case keymap.GiveUp:
		return giveUp(state)
	case keymap.Refresh:
		if again, effects, ok := reopenFor(state, Next{}); ok { // that loads the names
			return again, effects
		}
		return loadSchema(state)
	case keymap.Choose:
		return connect(state)
	case keymap.SwitchConnection:
		if state.Choice.Open { // the same key leads back
			return keepConnection(state), nil
		}
		return offerConnections(state), nil
	case keymap.Disconnect:
		if state.Connection.Status == Disconnected {
			return state, nil
		}
		return leave(state, Disconnecting)
	case keymap.Toggle:
		return toggleNode(state), nil
	case keymap.Open:
		return openNode(state), nil
	case keymap.Close:
		return closeNode(state), nil
	case keymap.ShowRows:
		return inspect(state, Rows, false)
	case keymap.ShowAbout:
		return inspect(state, About, false)
	case keymap.EnterAbout:
		return inspect(state, About, true)
	case keymap.JumpToRow:
		return jumpToRow(state)
	case keymap.Follow:
		return follow(state)
	case keymap.ShowDefinition:
		return inspect(state, Definition, false)
	case keymap.OpenSearch:
		return openSearch(state, false), nil
	case keymap.OpenSearchUp:
		return openSearch(state, true), nil
	case keymap.AcceptSearch:
		return acceptSearch(state), nil
	case keymap.CancelSearch:
		return cancelSearch(state), nil
	case keymap.OpenFilter:
		return openFilter(state), nil
	case keymap.AcceptFilter:
		return acceptFilter(state), nil
	case keymap.CancelFilter:
		return cancelFilter(state), nil
	case keymap.FindNext:
		return searchAgain(state, 1), nil
	case keymap.FindPrevious:
		return searchAgain(state, -1), nil
	case keymap.ShowHistory:
		return openList(state, PastRuns)
	case keymap.ShowSaved:
		return openList(state, SavedQueries)
	case keymap.SaveEntry:
		return saveEntry(state), nil
	case keymap.DeleteQuery:
		return askDelete(state), nil
	case keymap.PutStatement:
		return putSelected(state)
	case keymap.PutBlock:
		return putBlock(state)
	case keymap.OpenStatement:
		return openStatement(state)
	case keymap.OpenRecord:
		return openRecord(state), nil
	case keymap.NextRow, keymap.PreviousRow:
		return moveRow(state, action), nil
	case keymap.Back:
		return stepBack(state)
	case keymap.Submit:
		return submitPassword(state)
	case keymap.Cancel:
		return cancelPassword(state), nil
	case keymap.EraseLetter:
		if state.Saving.Open {
			return editName(state, action), nil
		}
		return eraseLetter(state), nil
	case keymap.EraseAll:
		state.Connection.Typed = db.Secret{}
	case keymap.Quit:
		return leave(state, Quitting)
	}
	return state, nil
}

// focus moves to another pane, showing it if it was hidden, ending any zoom and
// remembering the pane it left.
func focus(state State, pane Pane) State {
	state = setHidden(state, pane, false)
	state.Previous, state.Focus, state.Zoomed = state.Focus, pane, false
	return state
}

// setHidden hides or shows a pane. The query pane is always shown.
func setHidden(state State, pane Pane, hidden bool) State {
	switch pane {
	case Sidebar:
		state.SidebarHidden = hidden
	case Results:
		state.ResultsHidden = hidden
	case Query:
	}
	return state
}
