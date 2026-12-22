package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// undoModel is the file list of one clean.
type undoModel struct {
	walk.TableModelBase
	items    []undoEntry
	ticked   []bool
	onChange func()
}

func (m *undoModel) RowCount() int { return len(m.items) }

func (m *undoModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.items) {
		return ""
	}
	if col == 0 {
		return m.items[row].Path
	}
	return strings.Join(m.items[row].Lines, "  |  ")
}

func (m *undoModel) Checked(row int) bool {
	return row >= 0 && row < len(m.ticked) && m.ticked[row]
}

func (m *undoModel) SetChecked(row int, checked bool) error {
	if row >= 0 && row < len(m.ticked) {
		m.ticked[row] = checked
		m.onChange()
	}
	return nil
}

// undo lets the user pick files of an earlier clean and puts them back.
func (a *app) undo() {
	if a.busy {
		return
	}
	logs := listUndo()
	if len(logs) == 0 {
		walk.MsgBox(a.mw, "SRT Cleaner", "There is no clean to undo yet.\n\nFrom now on the originals are kept each time you clean with \"Overwrite originals\".", walk.MsgBoxIconInformation)
		return
	}
	var names []string
	for _, p := range logs {
		names = append(names, undoName(p))
	}
	var (
		dlg           *walk.Dialog
		cb            *walk.ComboBox
		tv            *walk.TableView
		info          *walk.Label
		okPB, closePB *walk.PushButton
		allPB, nonePB *walk.PushButton
		picked        []undoEntry
		m             = &undoModel{}
	)
	count := func() {
		n := 0
		for _, t := range m.ticked {
			if t {
				n++
			}
		}
		info.SetText(fmt.Sprintf("%d file(s) in this clean, %d ticked", len(m.items), n))
		okPB.SetEnabled(n > 0)
	}
	m.onChange = count
	load := func(i int) {
		m.items, m.ticked = nil, nil
		if i >= 0 && i < len(logs) {
			es, err := readUndo(logs[i])
			if err != nil {
				a.setStatus("Cannot read " + logs[i] + ": " + err.Error())
			}
			m.items, m.ticked = es, make([]bool, len(es))
		}
		m.PublishRowsReset()
		count()
	}
	tickAll := func(on bool) func() {
		return a.guard(func() {
			for i := range m.ticked {
				m.ticked[i] = on
			}
			if len(m.items) > 0 {
				m.PublishRowsChanged(0, len(m.items)-1)
			}
			count()
		})
	}
	err := Dialog{
		AssignTo:     &dlg,
		Title:        "Undo a clean",
		MinSize:      Size{Width: 640, Height: 360},
		Size:         Size{Width: 860, Height: 480},
		Layout:       VBox{},
		CancelButton: &closePB,
		Children: []Widget{
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					Label{Text: "Clean of:"},
					ComboBox{AssignTo: &cb, Model: names, OnCurrentIndexChanged: a.guard(func() { load(cb.CurrentIndex()) })},
					HSpacer{},
					PushButton{AssignTo: &allPB, Text: "Tick all", OnClicked: tickAll(true)},
					PushButton{AssignTo: &nonePB, Text: "Untick all", OnClicked: tickAll(false)},
				},
			},
			TableView{
				AssignTo:   &tv,
				CheckBoxes: true,
				Columns: []TableViewColumn{
					{Title: "File", Width: 430},
					{Title: "What was removed", Width: 370},
				},
				Model: m,
			},
			Label{Text: "Ticked files get back exactly what they held before that clean. A file that changed since then is left alone."},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					Label{AssignTo: &info, Text: " ", MinSize: Size{Width: 260}},
					HSpacer{},
					PushButton{AssignTo: &okPB, Text: "Restore ticked files", Enabled: false, MinSize: Size{Width: 150}, OnClicked: a.guard(func() {
						for i, t := range m.ticked {
							if t {
								picked = append(picked, m.items[i])
							}
						}
						dlg.Accept()
					})},
					PushButton{AssignTo: &closePB, Text: "Close", OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		walk.MsgBox(a.mw, "SRT Cleaner", err.Error(), walk.MsgBoxIconError)
		return
	}
	cb.SetCurrentIndex(0)
	load(0) // no change event when the first one is already selected
	if dlg.Run() == walk.DlgCmdOK && len(picked) > 0 {
		a.restore(picked)
	}
}

// restore works like a clean: in the background, with progress and Stop.
func (a *app) restore(todo []undoEntry) {
	a.invalidatePreview() // the rows no longer match the files
	a.cancel.Store(false)
	a.stopNote = ""
	a.setBusy(true)
	a.progress.SetRange(0, len(todo))
	a.progress.SetValue(0)
	start := time.Now()
	var doneN atomic.Int64
	var current atomic.Value
	current.Store("")
	tk := a.startTicker(func() {
		a.progress.SetValue(int(doneN.Load()))
		a.setStatus(workMessage("Restoring", int(doneN.Load()), len(todo), current.Load().(string), time.Since(start)))
	})
	go func() {
		defer a.workerRecover()
		defer tk.stop()
		lw := &logWriter{emit: tk.append}
		lw.Printf("\n%s\n", header("UNDO the clean of "+undoName(todo[0].undoLog)))
		var r restoreResult
		r.Todo = len(todo)
		for _, e := range todo {
			if a.cancel.Load() {
				r.Stopped = true
				lw.Printf("  STOPPED by user, %d file(s) not restored\n", len(todo)-r.Done)
				break
			}
			current.Store(e.Path)
			switch err := e.restore(); {
			case err == nil:
				r.Restored++
				lw.Printf("  RESTORED  %s\n", e.Path)
			case errors.Is(err, errUndoNothing):
				r.Same++
				lw.Printf("  SAME      %s: %v\n", e.Path, err)
			default:
				r.Failed++
				lw.Printf("  NOT RESTORED  %s: %v\n", e.Path, err)
			}
			r.Done++
			doneN.Add(1)
		}
		done := restoreMessage(r)
		lw.Printf("%s\n", done)
		saved := lw.save()
		tk.stop()
		a.mw.Synchronize(func() {
			tk.flush()
			a.progress.SetValue(r.Done)
			a.setBusy(false)
			a.summary.SetText(done)
			if saved != "" {
				done += "  Log: " + filepath.Clean(saved)
			}
			a.setStatus(done)
			if r.Failed > 0 {
				a.tabs.SetCurrentIndex(1) // the reasons are in the log
			}
			a.focusNext()
			if a.closeWhenDone {
				a.mw.Close()
			}
		})
	}()
}

// editSkipFolders edits the list of folders that are never scanned.
func (a *app) editSkipFolders() {
	if a.busy {
		return
	}
	var (
		dlg          *walk.Dialog
		te           *walk.TextEdit
		okPB, cancel *walk.PushButton
		out          string
	)
	err := Dialog{
		AssignTo:     &dlg,
		Title:        "Skip folders",
		MinSize:      Size{Width: 560, Height: 340},
		Layout:       VBox{},
		CancelButton: &cancel,
		Children: []Widget{
			Label{Text: "Folders that are never scanned, one per line:"},
			TextEdit{AssignTo: &te, VScroll: true, Text: skipText(a.s.SkipDirs), MinSize: Size{Height: 160}},
			Label{Text: "A name skips every folder with that name:   backup-cold\nA full path skips one folder:   \\\\server\\share\\ebooks\nFolders in your scan list are always scanned."},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					PushButton{Text: "Add a folder…", OnClicked: a.guard(func() {
						fd := walk.FileDialog{Title: "Choose a folder to skip"}
						if ok, err := fd.ShowBrowseFolder(dlg); err == nil && ok {
							t := strings.TrimRight(te.Text(), "\r\n")
							if t != "" {
								t += "\r\n"
							}
							te.SetText(t + fd.FilePath)
						}
					})},
					HSpacer{},
					PushButton{AssignTo: &okPB, Text: "Save", OnClicked: func() { out = te.Text(); dlg.Accept() }},
					PushButton{AssignTo: &cancel, Text: "Cancel", OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		walk.MsgBox(a.mw, "SRT Cleaner", err.Error(), walk.MsgBoxIconError)
		return
	}
	dlg.Starting().Attach(func() {
		te.SetFocus()
		n := te.TextLength()
		te.SetTextSelection(n, n) // else all text is selected and typing would wipe the list
	})
	if dlg.Run() != walk.DlgCmdOK {
		return
	}
	old := strings.Join(a.s.SkipDirs, "\n")
	a.s.SkipDirs = cleanSkipEntries(strings.Split(strings.ReplaceAll(out, "\r", ""), "\n"))
	if strings.Join(a.s.SkipDirs, "\n") != old {
		a.invalidatePreview()
	}
	a.showSkipCount()
	if err := a.s.save(); err != nil {
		a.setStatus("The list was not saved: " + err.Error())
		return
	}
	a.setStatus(fmt.Sprintf("%d folder(s) on the skip list. It counts from the next scan.", len(a.s.SkipDirs)))
}

// showSkipCount keeps the list visible: a forgotten entry must not look like
// "no adverts found".
func (a *app) showSkipCount() {
	t := "Skip folders…"
	if n := len(a.s.SkipDirs); n > 0 {
		t = fmt.Sprintf("Skip folders (%d)…", n)
	}
	a.skipPB.SetText(t)
}
