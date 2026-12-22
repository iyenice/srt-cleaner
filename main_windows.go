//go:build windows

package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

//go:embed icon64.png
var iconPNG []byte

const subFilter = "Subtitles (*.srt;*.sub;*.ass;*.ssa;*.vtt)|*.srt;*.sub;*.ass;*.ssa;*.vtt|All files (*.*)|*.*"

type app struct {
	mw            *walk.MainWindow
	s             *Settings
	rootsLB       *walk.ListBox
	rootsMdl      *rootsModel
	tickBtns      []*walk.PushButton
	closeWhenDone bool
	pathLE        *walk.LineEdit
	recursiveCB   *walk.CheckBox
	backupCB      *walk.CheckBox
	skipSeenCB    *walk.CheckBox
	overwriteRB   *walk.RadioButton
	copiesRB      *walk.RadioButton
	scanPB        *walk.PushButton
	cleanPB       *walk.PushButton
	stopPB        *walk.PushButton
	rootBtns      []*walk.PushButton // off while a scan or clean runs
	skipPB        *walk.PushButton
	progress      *walk.ProgressBar
	status        *walk.StatusBarItem
	summary       *walk.Label
	tabs          *walk.TabWidget
	table         *walk.TableView
	logTE         *walk.TextEdit
	model         *hitModel
	reports       []*FileReport
	scanRoots     []string
	busy          bool
	cancel        atomic.Bool
	ctxRow        int    // row under the last right-click: -1 = empty space, -2 = keyboard menu
	stopNote      string // shown at the front of the summary after Stop
}

// ---------- preview table model ----------

type hitModel struct {
	walk.TableModelBase
	hits     []*Hit
	roots    []string
	onChange func()
}

func (m *hitModel) RowCount() int { return len(m.hits) }

func (m *hitModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.hits) {
		return ""
	}
	h := m.hits[row]
	switch col {
	case 0:
		return relName(m.roots, h.File.Path)
	case 1:
		return h.Cue.Index + 1
	case 2:
		return h.Cue.Time
	case 3:
		return short(h.Cue.Text, 300)
	case 4:
		if h.State != "" {
			return h.State
		}
		if h.File.LastErr != "" && h.Remove {
			return "not saved, press Clean to retry: " + h.File.LastErr
		}
		if h.Verdict == Promo {
			return "promo · " + h.Reason
		}
		return "check · " + h.Reason
	}
	return ""
}

// Checked: rows that are already done show no tick, so the boxes always match
// the "N ticked" count in the header.
func (m *hitModel) Checked(row int) bool {
	return row >= 0 && row < len(m.hits) && m.hits[row].Remove && m.hits[row].State == ""
}

func (m *hitModel) SetChecked(row int, checked bool) error {
	if row < 0 || row >= len(m.hits) {
		return nil
	}
	if m.hits[row].State == "" {
		m.hits[row].Remove = checked
	}
	if m.onChange != nil {
		m.onChange()
	}
	return nil
}

func (m *hitModel) StyleCell(st *walk.CellStyle) {
	if st.Row() < 0 || st.Row() >= len(m.hits) {
		return
	}
	h := m.hits[st.Row()]
	switch {
	case strings.HasPrefix(h.State, "error"), h.State == "" && h.File.LastErr != "" && h.Remove:
		st.TextColor = walk.RGB(190, 30, 30)
	case h.State != "":
		st.TextColor = walk.RGB(130, 130, 130)
	case h.Verdict == Suspect:
		st.BackgroundColor = walk.RGB(255, 244, 200)
	}
}

// ---------- main ----------

func main() {
	if alreadyRunning() {
		return
	}
	a := &app{s: loadSettings(), model: &hitModel{}, ctxRow: -2}
	a.model.onChange = a.updateSummary
	if err := a.build(); err != nil {
		walk.MsgBox(nil, "SRT Cleaner", err.Error(), walk.MsgBoxIconError)
		return
	}
	a.mw.Run()
}

func (a *app) build() error {
	a.rootBtns = make([]*walk.PushButton, 7)
	a.tickBtns = make([]*walk.PushButton, 3)
	nb := 0
	btn := func(text string, f func()) PushButton {
		i := nb
		nb++
		return PushButton{AssignTo: &a.rootBtns[i], Text: text, OnClicked: a.guard(f)}
	}
	accent := walk.RGB(32, 92, 190)
	white := walk.RGB(255, 255, 255)
	soft := walk.RGB(214, 228, 255)
	grey := walk.RGB(110, 110, 110)
	var logo *walk.Bitmap
	if img, err := png.Decode(bytes.NewReader(iconPNG)); err == nil {
		logo, _ = walk.NewBitmapFromImageForDPI(img, 96)
	}
	if logo == nil {
		logo, _ = walk.NewBitmapForDPI(walk.Size{Width: 1, Height: 1}, 96)
	}
	bold := Font{Family: "Segoe UI", PointSize: 10, Bold: true}
	section := Font{Family: "Segoe UI", PointSize: 10, Bold: true}
	err := MainWindow{
		AssignTo:       &a.mw,
		Title:          windowTitle,
		Font:           Font{Family: "Segoe UI", PointSize: 9},
		MinSize:        Size{Width: 780, Height: 620},
		Size:           Size{Width: 1060, Height: 780},
		Layout:         VBox{MarginsZero: true, SpacingZero: true},
		OnDropFiles:    func(files []string) { a.guard(func() { a.onDrop(files) })() },
		StatusBarItems: []StatusBarItem{{AssignTo: &a.status, Text: "Ready. Add folders, scan, check the preview, then clean.", Width: 3000}},
		Children: []Widget{
			// ---- header band ----
			Composite{
				Background: SolidColorBrush{Color: accent},
				MinSize:    Size{Height: 64},
				MaxSize:    Size{Height: 64},
				Layout:     HBox{Margins: Margins{Left: 16, Top: 8, Right: 16, Bottom: 8}, Spacing: 12},
				Children: []Widget{
					ImageView{Image: logo, Mode: ImageViewModeZoom, MinSize: Size{Width: 44, Height: 44}, MaxSize: Size{Width: 44, Height: 44}, Background: SolidColorBrush{Color: accent}},
					Composite{
						Background: SolidColorBrush{Color: accent},
						Layout:     VBox{MarginsZero: true, SpacingZero: true},
						Children: []Widget{
							Label{Text: "SRT Cleaner", TextColor: white, Background: SolidColorBrush{Color: accent}, Font: Font{Family: "Segoe UI Semibold", PointSize: 16}},
							Label{Text: "Removes YTS / YIFY promo and credit lines from subtitle files", TextColor: soft, Background: SolidColorBrush{Color: accent}},
						},
					},
					HSpacer{},
					Label{Text: "v" + appVersion, TextColor: soft, Background: SolidColorBrush{Color: accent}},
				},
			},
			// ---- body ----
			Composite{
				StretchFactor: 1,
				Layout:        VBox{Margins: Margins{Left: 14, Top: 10, Right: 14, Bottom: 8}},
				Children: []Widget{
					VSplitter{
						Children: []Widget{
							Composite{
								Layout: VBox{MarginsZero: true},
								Children: []Widget{
									// step 1
									Composite{
										Layout: HBox{MarginsZero: true},
										Children: []Widget{
											Label{Text: "1   Folders to scan", Font: section},
											HSpacer{},
											btn("Add folder…", a.addFolder),
											btn("Add files…", a.addFiles),
											btn("Network / NAS…", func() { a.browseNetwork(a.s.LastServer) }),
											btn("Remove", a.removeRoots),
											btn("Clear", a.clearRoots),
										},
									},
									ListBox{
										AssignTo:        &a.rootsLB,
										MultiSelection:  true,
										MinSize:         Size{Height: 100},
										OnItemActivated: a.guard(a.openSelectedRoot),
										OnKeyDown: func(k walk.Key) {
											if k == walk.KeyDelete {
												a.guard(a.removeRoots)()
											}
										},
									},
									Composite{
										Layout: HBox{MarginsZero: true},
										Children: []Widget{
											LineEdit{
												AssignTo:  &a.pathLE,
												CueBanner: `Type or paste a path and press Enter   —   D:\Movies    Z:\    \\server\share\folder`,
												OnKeyDown: func(k walk.Key) {
													if k == walk.KeyReturn {
														a.guard(a.addTyped)()
													}
												},
											},
											btn("Add path", a.addTyped),
										},
									},
									Label{Text: "Tip: drag folders or subtitle files onto this window. Double-click a folder in the list to open it. Del removes it.", TextColor: grey},
									VSpacer{Size: 6},
									// step 2
									Composite{
										Layout: HBox{MarginsZero: true, Spacing: 14},
										Children: []Widget{
											Label{Text: "2   Options", Font: section},
											CheckBox{AssignTo: &a.recursiveCB, Text: "Include subfolders", Checked: a.s.Recursive, OnClicked: a.guard(a.invalidatePreview)},
											Label{Text: "Save as:", TextColor: grey},
											Composite{
												Layout: HBox{MarginsZero: true},
												Children: []Widget{
													RadioButton{AssignTo: &a.overwriteRB, Text: "Overwrite originals", OnClicked: a.guard(a.syncOptions)},
													RadioButton{AssignTo: &a.copiesRB, Text: "Cleaned copies (name.clean.srt)", OnClicked: a.guard(a.syncOptions)},
												},
											},
											CheckBox{AssignTo: &a.backupCB, Text: "Keep a .bak backup", Checked: false},
											CheckBox{AssignTo: &a.skipSeenCB, Text: "Skip unchanged files", Checked: a.s.SkipSeen, OnClicked: a.guard(a.invalidatePreview),
												ToolTipText: "Files where nothing was found are not read again until their size or date changes. Untick to check everything."},
											PushButton{AssignTo: &a.skipPB, Text: "Skip folders…", OnClicked: a.guard(a.editSkipFolders)},
											HSpacer{},
										},
									},
									VSpacer{Size: 6},
									// step 3
									Composite{
										Layout: HBox{MarginsZero: true},
										Children: []Widget{
											Label{Text: "3   Run", Font: section},
											PushButton{AssignTo: &a.scanPB, Text: "Scan && preview", Font: bold, MinSize: Size{Width: 160, Height: 36}, OnClicked: a.guard(a.scan)},
											PushButton{AssignTo: &a.cleanPB, Text: "Clean ticked cues", Font: bold, MinSize: Size{Width: 190, Height: 36}, Enabled: false, OnClicked: a.guard(a.clean)},
											PushButton{AssignTo: &a.stopPB, Text: "Stop", MinSize: Size{Height: 36}, Enabled: false, OnClicked: func() { a.cancel.Store(true) }},
											btn("Undo…", a.undo),
											ProgressBar{AssignTo: &a.progress, MinSize: Size{Height: 20}},
										},
									},
								},
							},
							TabWidget{
								AssignTo:      &a.tabs,
								StretchFactor: 3,
								Pages: []TabPage{
									{
										Title:  "Preview",
										Layout: VBox{},
										Children: []Widget{
											Composite{
												Layout: HBox{MarginsZero: true},
												Children: []Widget{
													Label{AssignTo: &a.summary, EllipsisMode: EllipsisEnd, Text: "Nothing scanned yet.", Font: Font{Family: "Segoe UI", PointSize: 9, Bold: true}},
													HSpacer{},
													Label{Text: "Yellow = check first  ·  right-click a row for rules", TextColor: grey, ToolTipText: "Yellow rows are not removed unless you tick them. Right-click a row to add your own rule."},
													PushButton{AssignTo: &a.tickBtns[0], Text: "Tick all", OnClicked: a.guard(func() { a.tick(func(h *Hit) bool { return true }) })},
													PushButton{AssignTo: &a.tickBtns[1], Text: "Untick all", OnClicked: a.guard(func() { a.tick(func(h *Hit) bool { return false }) })},
													PushButton{AssignTo: &a.tickBtns[2], Text: "Promo only", OnClicked: a.guard(func() { a.tick(func(h *Hit) bool { return h.Verdict == Promo }) })},
												},
											},
											TableView{
												AssignTo:        &a.table,
												CheckBoxes:      true,
												MultiSelection:  true,
												OnItemActivated: a.guard(func() { a.showFileOf(a.table.CurrentIndex()) }),
												// a right-click closed without a choice must not decide the row
												// of a menu opened from the keyboard later
												OnKeyDown: func(walk.Key) { a.ctxRow = -2 },
												OnMouseDown: func(x, y int, button walk.MouseButton) {
													if button == walk.RightButton {
														a.ctxRow = a.table.IndexAt(x, y)
													}
												},
												ContextMenuItems: []MenuItem{
													Action{Text: "Always remove lines like this…", OnTriggered: a.guard(func() { a.teach(ruleKindRemove) })},
													Action{Text: "Never flag lines like this…", OnTriggered: a.guard(func() { a.teach(ruleKindKeep) })},
													Separator{},
													Action{Text: "Show file in Explorer", OnTriggered: a.guard(func() {
														if i := a.menuRow(); i >= 0 {
															a.showFileOf(i)
														}
													})},
													Action{Text: "Open my rules (rules.txt)", OnTriggered: a.guard(a.openRulesFile)},
												},
												Columns: []TableViewColumn{
													{Title: "File", Width: 330},
													{Title: "Cue", Width: 55, Alignment: AlignFar},
													{Title: "Time", Width: 95},
													{Title: "Text", Width: 340},
													{Title: "Why / result", Width: 190},
												},
												Model: a.model,
											},
										},
									},
									{
										Title:  "Log",
										Layout: VBox{},
										Children: []Widget{
											TextEdit{AssignTo: &a.logTE, ReadOnly: true, VScroll: true, HScroll: true, Font: Font{Family: "Consolas", PointSize: 9}},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}.Create()
	if err != nil {
		return err
	}
	if img, err := png.Decode(bytes.NewReader(iconPNG)); err == nil {
		if ic, err := walk.NewIconFromImageForDPI(img, 96); err == nil {
			a.mw.SetIcon(ic)
		}
	}
	a.overwriteRB.SetChecked(a.s.Overwrite)
	a.copiesRB.SetChecked(!a.s.Overwrite)
	a.backupCB.SetChecked(false) // never pre-ticked: tick it yourself if you want .bak files
	a.syncOptions()
	a.showSkipCount()
	a.refreshRoots()
	if a.s.W > 400 && a.s.H > 300 {
		b := a.mw.BoundsPixels()
		a.mw.SetBoundsPixels(walk.Rectangle{X: b.X, Y: b.Y, Width: a.s.W, Height: a.s.H})
	}
	if a.s.Maximized {
		win.ShowWindow(a.mw.Handle(), win.SW_MAXIMIZE)
	}
	if a.s.Note != "" {
		a.setStatus(a.s.Note)
		a.summary.SetText(a.s.Note)
	}
	a.logTE.SetMaxLength(0x7FFFFFFE) // default edit limit is 32K characters
	a.mw.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		if a.busy {
			// let the files being saved finish so nothing is left half-written
			*canceled = true
			a.cancel.Store(true)
			a.closeWhenDone = true
			a.setStatus("Stopping… the window closes as soon as the files being saved are finished.")
			return
		}
		a.cancel.Store(true)
		a.captureOptions()
		if win.IsZoomed(a.mw.Handle()) {
			a.s.Maximized = true
		} else {
			a.s.Maximized = false
			b := a.mw.BoundsPixels()
			a.s.W, a.s.H = b.Width, b.Height
		}
		a.s.save()
	})
	return nil
}

// ---------- folder list ----------

func cleanPath(p string) string {
	p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"`))
	p = strings.ReplaceAll(p, "/", `\`)
	if len(p) > 3 {
		p = strings.TrimRight(p, `\`)
	}
	if len(p) == 2 && p[1] == ':' {
		p += `\`
	}
	return p
}

func (a *app) addRoot(p string) bool { return a.addRoots([]string{p}) > 0 }

// addRoots adds folders or files that are not in the list yet and returns how
// many. The list is saved once, not for every file of a large selection.
func (a *app) addRoots(paths []string) int {
	have := map[string]bool{}
	for _, r := range a.s.Roots {
		have[strings.ToLower(r)] = true
	}
	n := 0
	for _, p := range paths {
		if p = cleanPath(p); p == "" {
			continue
		}
		if full, err := filepath.Abs(p); err == nil && !filepath.IsAbs(p) {
			p = full // "films" must mean the same folder at the next start
		}
		if k := strings.ToLower(p); !have[k] {
			have[k] = true
			a.s.Roots = append(a.s.Roots, p)
			n++
		}
	}
	if n > 0 {
		a.refreshRoots()
		a.s.save()
		a.invalidatePreview()
	}
	return n
}

// rootsModel is a bounds-checked list model: walk asks for items at stale
// indexes after removals in a multi-selection ListBox, which used to crash.
type rootsModel struct {
	walk.ListModelBase
	items []string
}

func (m *rootsModel) ItemCount() int { return len(m.items) }

func (m *rootsModel) Value(i int) interface{} {
	if i < 0 || i >= len(m.items) {
		return ""
	}
	return m.items[i]
}

func (a *app) refreshRoots() {
	// deselect everything first so walk has no stale selection to restore
	a.rootsLB.SendMessage(win.LB_SETSEL, 0, ^uintptr(0))
	if a.rootsMdl == nil {
		a.rootsMdl = &rootsModel{}
		a.rootsMdl.items = append([]string{}, a.s.Roots...)
		a.rootsLB.SetModel(a.rootsMdl)
		return
	}
	a.rootsMdl.items = append([]string{}, a.s.Roots...)
	a.rootsMdl.PublishItemsReset()
}

func (a *app) removeRoots() {
	if a.busy {
		return
	}
	sel := a.rootsLB.SelectedIndexes()
	if len(sel) == 0 {
		a.setStatus("Select one or more lines in the list first.")
		return
	}
	drop := map[int]bool{}
	for _, i := range sel {
		drop[i] = true
	}
	var keep []string
	for i, r := range a.s.Roots {
		if !drop[i] {
			keep = append(keep, r)
		}
	}
	a.s.Roots = keep
	a.refreshRoots()
	a.s.save()
	a.invalidatePreview()
}

func (a *app) clearRoots() {
	if a.busy || len(a.s.Roots) == 0 {
		return
	}
	a.s.Roots = nil
	a.refreshRoots()
	a.s.save()
	a.invalidatePreview()
}

func (a *app) onDrop(files []string) {
	if a.busy {
		return
	}
	var ok []string
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && (st.IsDir() || isSubtitle(f)) {
			ok = append(ok, f)
		}
	}
	a.setStatus(fmt.Sprintf("Added %d item(s) by drag and drop.", a.addRoots(ok)))
}

func (a *app) addFolder() {
	dlg := walk.FileDialog{Title: "Choose a folder with subtitles (or a movies folder)"}
	if len(a.s.Roots) > 0 {
		dlg.InitialDirPath = a.s.Roots[len(a.s.Roots)-1]
	}
	if ok, _ := dlg.ShowBrowseFolder(a.mw); ok && dlg.FilePath != "" {
		a.addRoot(dlg.FilePath)
	}
}

func (a *app) addFiles() {
	dlg := walk.FileDialog{Title: "Choose subtitle files", Filter: subFilter}
	if ok, _ := dlg.ShowOpenMultiple(a.mw); ok {
		a.addRoots(dlg.FilePaths)
	}
}

// addTyped accepts a local path, mapped drive, \\server\share\folder or just \\server.
func (a *app) addTyped() {
	p := cleanPath(a.pathLE.Text())
	if p == "" {
		a.setStatus("Type a folder path first.")
		return
	}
	if strings.HasPrefix(p, `\\`) && !strings.Contains(strings.TrimLeft(p, `\`), `\`) {
		// only a server name: open the network browser there
		a.pathLE.SetText("")
		a.browseNetwork(strings.TrimLeft(p, `\`))
		return
	}
	a.setStatus("Checking " + p + " …")
	go func() {
		defer a.workerRecover()
		_, err := os.Stat(p)
		if err != nil && strings.HasPrefix(p, `\\`) && needsLogin(err) {
			done := make(chan bool)
			a.mw.Synchronize(func() {
				cancelled, lerr := promptLogin(uintptr(a.mw.Handle()), p)
				done <- !cancelled && lerr == nil
			})
			if <-done {
				_, err = os.Stat(p)
			}
		}
		a.mw.Synchronize(func() {
			if a.busy {
				return // a scan was started meanwhile: the path stays in the box
			}
			if err != nil {
				a.setStatus("Folder not reachable: " + p + " — " + friendlyNetErr(err))
				return
			}
			a.addRoot(p)
			a.pathLE.SetText("")
			a.setStatus("Added " + p)
		})
	}()
}

func (a *app) openSelectedRoot() {
	i := caretIndex(a.rootsLB)
	if i >= 0 && i < len(a.s.Roots) {
		exec.Command("explorer", a.s.Roots[i]).Start()
	}
}

// ---------- options ----------

func (a *app) syncOptions() {
	a.backupCB.SetEnabled(a.overwriteRB.Checked())
}

func (a *app) captureOptions() {
	a.s.Recursive = a.recursiveCB.Checked()
	a.s.Overwrite = a.overwriteRB.Checked()
	a.s.Backup = a.backupCB.Checked()
	a.s.SkipSeen = a.skipSeenCB.Checked()
}

func (a *app) options() CleanOptions {
	a.captureOptions()
	return CleanOptions{Overwrite: a.s.Overwrite, Backup: a.s.Backup}
}

// ---------- status helpers ----------

func (a *app) setStatus(s string) {
	a.status.SetText(s)
	a.status.SetToolTipText(s) // the whole text, also when a small window cuts the line
}

func (a *app) setBusy(b bool) {
	a.busy = b
	a.scanPB.SetEnabled(!b)
	a.stopPB.SetEnabled(b)
	a.cleanPB.SetEnabled(!b && a.tickedCount() > 0)
	a.rootsLB.SetEnabled(!b)
	a.pathLE.SetEnabled(!b)
	for _, pb := range a.rootBtns {
		pb.SetEnabled(!b)
	}
	for _, pb := range a.tickBtns {
		pb.SetEnabled(!b)
	}
	a.table.SetEnabled(!b)
	a.recursiveCB.SetEnabled(!b)
	a.skipPB.SetEnabled(!b)
	a.skipSeenCB.SetEnabled(!b)
	a.overwriteRB.SetEnabled(!b)
	a.copiesRB.SetEnabled(!b)
	a.backupCB.SetEnabled(!b && a.overwriteRB.Checked())
}

// focusNext puts keyboard focus on the next step after a scan or clean
// (disabling the pressed button would otherwise send it to the top).
func (a *app) focusNext() {
	if a.closeWhenDone {
		return
	}
	if a.cleanPB.Enabled() {
		a.cleanPB.SetFocus()
	} else {
		a.scanPB.SetFocus()
	}
}

func (a *app) tickedCount() int {
	n := 0
	for _, h := range a.model.hits {
		if h.Remove && h.State == "" {
			n++
		}
	}
	return n
}

func (a *app) updateSummary() {
	a.table.Invalidate() // rows change state without changing in number
	var promo, check, ticked, removed, failed, retry int
	files := map[*FileReport]bool{}
	doneFiles := map[*FileReport]bool{}
	for _, h := range a.model.hits {
		if h.State != "" {
			switch {
			case strings.HasPrefix(h.State, "removed"):
				removed++
				doneFiles[h.File] = true
			case strings.HasPrefix(h.State, "error"):
				failed++
			}
			continue
		}
		if h.Verdict == Promo {
			promo++
		} else {
			check++
		}
		if h.Remove {
			ticked++
			files[h.File] = true
			if h.File.LastErr != "" {
				retry++
			}
		}
	}
	pending := fmt.Sprintf("%d promo + %d to check  ·  %d ticked in %d file(s) will be removed", promo, check, ticked, len(files))
	switch {
	case len(a.model.hits) == 0:
		a.summary.SetText("Nothing to remove.")
	case removed == 0 && failed == 0 && retry == 0:
		a.summary.SetText(pending)
	default:
		done := fmt.Sprintf("Done: %d cue(s) removed from %d file(s)", removed, len(doneFiles))
		if failed > 0 {
			done += fmt.Sprintf("  ·  %d cue(s) NOT removed: scan again first (red rows, details in the Log tab)", failed)
		}
		if retry > 0 {
			done += fmt.Sprintf("  ·  %d cue(s) not saved yet: press Clean to retry (red rows)", retry)
		}
		if promo+check > 0 {
			done += "  ·  still listed: " + pending
		}
		a.summary.SetText(done)
	}
	if a.stopNote != "" && len(a.model.hits) == 0 {
		a.summary.SetText(a.stopNote)
	} else if a.stopNote != "" {
		a.summary.SetText(a.stopNote + "  ·  " + a.summary.Text())
	}
	if ticked > 0 {
		a.cleanPB.SetText(fmt.Sprintf("Clean %d ticked cue(s)", ticked))
	} else {
		a.cleanPB.SetText("Clean ticked cues")
	}
	if !a.busy {
		a.cleanPB.SetEnabled(ticked > 0)
	}
}

func (a *app) tick(f func(*Hit) bool) {
	if a.busy {
		return
	}
	for _, h := range a.model.hits {
		if h.State == "" {
			h.Remove = f(h)
		}
	}
	if n := len(a.model.hits); n > 0 {
		a.model.PublishRowsChanged(0, n-1)
	}
	a.updateSummary()
}

// invalidatePreview: folders or options changed, so the old preview no longer
// matches what Clean would do.
func (a *app) invalidatePreview() {
	if a.busy || (a.reports == nil && len(a.model.hits) == 0) {
		return
	}
	a.reports = nil
	a.model.hits = nil
	a.model.PublishRowsReset()
	a.updateSummary()
	a.summary.SetText("Folders or options changed — press Scan & preview again.")
}

// menuRow: the row a context-menu command applies to. A right-click on empty
// space gives -1 (and a hint), never the previously selected row.
func (a *app) menuRow() int {
	i := a.ctxRow
	a.ctxRow = -2
	if i == -2 { // opened from the keyboard: the focused row
		i = a.table.CurrentIndex()
	}
	if i < 0 || i >= len(a.model.hits) {
		a.setStatus("Right-click a row in the preview, not the empty space below it.")
		return -1
	}
	return i
}

func (a *app) showFileOf(i int) {
	if i < 0 || i >= len(a.model.hits) {
		return
	}
	p := a.model.hits[i].File.Path
	cmd := exec.Command("explorer")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer /select,"` + p + `"`}
	cmd.Start()
}

// ---------- your own rules ----------

// teach adds a "remove" or "keep" rule from the selected preview row.
func (a *app) teach(kind string) {
	if a.busy {
		return
	}
	i := a.menuRow()
	if i < 0 {
		return
	}
	title, explain := "Always remove", "Every line that contains this text will be removed (ticked) from now on:"
	if kind == ruleKindKeep {
		title, explain = "Never flag", "Lines that contain this text will no longer be listed or removed:"
	}
	phrase, ok := a.askPhrase(title, explain, suggestPhrase(a.model.hits[i]))
	if !ok {
		return
	}
	ur, err := addUserRule(kind, phrase)
	if err != nil {
		walk.MsgBox(a.mw, "SRT Cleaner", "The rule was not saved: "+err.Error(), walk.MsgBoxIconWarning)
		return
	}
	customRules.Store(ur)
	hits, changed := applyUserRules(ur, a.reports)
	a.model.hits = hits
	a.model.PublishRowsReset()
	a.updateSummary()
	a.setStatus(fmt.Sprintf("Rule saved to %s. %d row(s) in this preview updated. Scan again to apply it to lines that were not listed.", rulesPath(), changed))
}

// askPhrase lets the user shorten the text to the part that matters.
func (a *app) askPhrase(title, explain, initial string) (string, bool) {
	var (
		dlg          *walk.Dialog
		le           *walk.LineEdit
		okPB, cancel *walk.PushButton
		out          string
	)
	rc, err := Dialog{
		AssignTo:      &dlg,
		Title:         title,
		MinSize:       Size{Width: 560, Height: 170},
		Layout:        VBox{},
		DefaultButton: &okPB,
		CancelButton:  &cancel,
		Children: []Widget{
			Label{Text: explain},
			LineEdit{AssignTo: &le, Text: initial},
			Label{Text: "Tip: shorten it to the part that never changes, such as the site name. Upper and lower case do not matter.", TextColor: walk.RGB(110, 110, 110)},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					HSpacer{},
					PushButton{AssignTo: &okPB, Text: "Save rule", OnClicked: func() { out = le.Text(); dlg.Accept() }},
					PushButton{AssignTo: &cancel, Text: "Cancel", OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Run(a.mw)
	return out, err == nil && rc == walk.DlgCmdOK && strings.TrimSpace(out) != ""
}

func (a *app) openRulesFile() {
	p := rulesPath()
	if _, err := os.Stat(p); os.IsNotExist(err) {
		if err := os.WriteFile(p, []byte(rulesFileHeader), 0o644); err != nil {
			a.setStatus("Could not create " + p + ": " + err.Error())
			return
		}
	}
	exec.Command("notepad", p).Start()
}

// ticker refreshes the window about 7 times a second while a scan or clean
// runs: the progress bar, the status line and the new log lines. The work
// itself never posts to the window for every line, because a fast scan would
// then keep it too busy to redraw. show runs on the UI thread.
type ticker struct {
	a    *app
	mu   sync.Mutex
	log  strings.Builder
	quit chan struct{}
	once sync.Once
}

func (a *app) startTicker(show func()) *ticker {
	t := &ticker{a: a, quit: make(chan struct{})}
	go func() {
		every := time.NewTicker(150 * time.Millisecond)
		defer every.Stop()
		var queued atomic.Bool // never more than one refresh waiting
		for {
			select {
			case <-t.quit:
				return
			case <-every.C:
			}
			if queued.Swap(true) {
				continue
			}
			a.mw.Synchronize(func() {
				queued.Store(false)
				select {
				case <-t.quit: // finished meanwhile: do not overwrite the result
				default:
					t.flush()
					show()
					if a.cancel.Load() {
						a.setStatus("Stopping … finishing the files being saved, if any.")
					}
				}
			})
		}
	}()
	return t
}

// append takes log text from the worker; flush puts it in the Log tab (UI thread).
func (t *ticker) append(s string) {
	t.mu.Lock()
	t.log.WriteString(s)
	t.mu.Unlock()
}

func (t *ticker) flush() {
	t.mu.Lock()
	s := t.log.String()
	t.log.Reset()
	t.mu.Unlock()
	if s != "" {
		t.a.logTE.AppendText(strings.ReplaceAll(s, "\n", "\r\n"))
	}
}

// stop ends the refreshes; the caller then flushes on the UI thread.
func (t *ticker) stop() { t.once.Do(func() { close(t.quit) }) }

// ---------- scan ----------

func (a *app) scan() {
	if a.busy {
		return
	}
	if len(a.s.Roots) == 0 {
		a.setStatus("Add at least one folder first (Add folder…, Network / NAS…, type a path, or drag and drop).")
		a.tabs.SetCurrentIndex(0)
		a.summary.SetText("Step 1 first: add a folder to scan (Add folder…, paste a path below the list, or drag one here).")
		a.pathLE.SetFocus()
		return
	}
	a.captureOptions()
	a.s.save()
	ur, err := readUserRules() // pick up hand edits to rules.txt
	if err != nil {
		walk.MsgBox(a.mw, "SRT Cleaner", "Your rules could not be read, so nothing was scanned (lines you protect with \"keep\" could be ticked).\n\n"+err.Error(), walk.MsgBoxIconWarning)
		return
	}
	customRules.Store(ur)
	roots := append([]string{}, a.s.Roots...)
	recursive, skipSeen := a.s.Recursive, a.s.SkipSeen
	skipDirs := append([]string{}, a.s.SkipDirs...)
	a.cancel.Store(false)
	a.stopNote = ""
	a.model.hits = nil
	a.model.roots = roots
	a.model.PublishRowsReset()
	a.logTE.SetText("")
	a.tabs.SetCurrentIndex(0)
	a.setBusy(true)
	a.table.Invalidate()
	a.progress.SetValue(0)
	a.progress.SetMarqueeMode(true) // the number of files is not known yet
	a.summary.SetText("Looking for subtitle files …")
	a.setStatus("Looking for subtitles …")

	start := time.Now()
	list := &listProgress{}
	var total, scanned atomic.Int64 // total is 0 while folders are being listed
	var current atomic.Value
	current.Store("")
	tk := a.startTicker(func() {
		if t := int(total.Load()); t > 0 {
			a.progress.SetValue(int(scanned.Load()))
			a.setStatus(workMessage("Scanning", int(scanned.Load()), t, current.Load().(string), time.Since(start)))
			return
		}
		folders, found, cur := list.get()
		a.setStatus(listMessage(folders, found, cur, time.Since(start)))
	})

	go func() {
		defer a.workerRecover()
		defer tk.stop()
		lw := &logWriter{emit: tk.append}
		lw.Printf("%s\n", header("PREVIEW (nothing changed yet)"))
		stamps := map[string]stamp{}
		for _, l := range ur.Ignored {
			lw.Printf("  RULES  ignored line in rules.txt: %s\n", l)
		}
		files, hidden, errs := collect(roots, recursive, a.cancel.Load, list, stamps, newSkipList(skipDirs))
		for _, e := range errs {
			lw.Printf("  ERROR  %v\n", e)
		}
		if left := list.skippedDirs(); len(left) > 0 {
			lw.Printf("  %d folder(s) left out because of your skip list:\n", len(left))
			for _, d := range left {
				lw.Printf("    %s\n", d)
			}
		}
		if recursive && !a.cancel.Load() {
			for _, e := range unmatched(skipDirs, list.skippedDirs()) {
				lw.Printf("  on your skip list but not found here: %s\n", e)
			}
		}
		for _, h := range hidden {
			lw.Printf("  HIDDEN %s  (not scanned: hidden file or link)\n", relName(roots, h))
		}
		// files that were checked before and have not changed are not read again
		checked := loadChecked(judgeID(customRules.Load()))
		if recursive && len(errs) == 0 && !a.cancel.Load() {
			checked.prune(roots, stamps)
		}
		unchanged := 0
		if skipSeen && !a.cancel.Load() {
			fresh := files[:0]
			for _, f := range files {
				if st, ok := stamps[f]; ok && checked.unchanged(f, st) {
					unchanged++
				} else {
					fresh = append(fresh, f)
				}
			}
			files = fresh
			if unchanged > 0 {
				lw.Printf("  %d file(s) checked before and not changed since: not read again\n", unchanged)
			}
		}
		a.mw.Synchronize(func() {
			a.progress.SetMarqueeMode(false)
			a.progress.SetRange(0, max(1, len(files)))
			a.progress.SetValue(0)
			a.summary.SetText(fmt.Sprintf("Scanning %d subtitle files …", len(files)))
		})
		total.Store(int64(len(files)))
		var reports []*FileReport
		var hits []*Hit
		scan := func(p string) *FileReport {
			current.Store(p)
			fr := ScanFile(p)
			scanned.Add(1)
			return fr
		}
		n := scanFiles(files, scanWorkers(), scan, a.cancel.Load, func(i int, fr *FileReport) {
			f := files[i]
			reports = append(reports, fr)
			hits = append(hits, fr.Hits...)
			checked.note(fr, stamps[f])
			rel := relName(roots, f)
			switch {
			case fr.Err != nil:
				lw.Printf("  ERROR  %s: %v\n", rel, fr.Err)
			case fr.Skipped != "":
				lw.Printf("  SKIP   %s: %s\n", rel, fr.Skipped)
			}
			for _, h := range fr.Hits {
				tag := "PROMO"
				if h.Verdict == Suspect {
					tag = "CHECK"
				}
				lw.Printf("  %s  %s  #%d %s  %s  [%s]\n", tag, rel, h.Cue.Index+1, h.Cue.Time, short(h.Cue.Text, 80), h.Reason)
			}
		})
		checked.save() // also after Stop: the next scan goes on from here
		// Stop while the folders were still being listed also counts
		stopped := n < len(files) || (n == 0 && unchanged == 0 && a.cancel.Load())
		if stopped {
			lw.Printf("  STOPPED by user after %d files\n", n)
		}
		var promo, check, skipped int
		var skipNotes []string
		pfiles := map[*FileReport]bool{}
		for _, fr := range reports {
			if fr.Skipped != "" || fr.Err != nil {
				skipped++
				why := fr.Skipped
				if fr.Err != nil {
					why = fr.Err.Error()
				}
				if len(skipNotes) < 1 {
					skipNotes = append(skipNotes, shortNote(filepath.Base(fr.Path)+": "+why, 70))
				}
			}
			for _, h := range fr.Hits {
				if h.Verdict == Promo {
					promo++
					pfiles[fr] = true
				} else {
					check++
				}
			}
		}
		breakdown := extBreakdown(reports)
		lw.Printf("\nSubtitle files read: %d  (%s)   unchanged, not read: %d   hidden, not scanned: %d\n", len(reports), breakdown, unchanged, len(hidden))
		note := strings.Join(skipNotes, "; ")
		if skipped > len(skipNotes) {
			note += "; more in the Log tab"
		}
		msg := scanMessage(scanResult{
			Scanned: len(reports), Total: len(files),
			Promo: promo, PromoFiles: len(pfiles), Check: check,
			Skipped: skipped, SkipNote: note,
			Hidden: len(hidden), Problems: len(errs) + len(ur.Ignored), Stopped: stopped, Unchanged: unchanged,
		})
		lw.Printf("\n%s\n", msg)
		tk.stop()
		a.mw.Synchronize(func() {
			tk.flush()
			a.progress.SetValue(n)
			a.reports = reports
			a.scanRoots = roots
			a.model.hits = hits
			a.model.PublishRowsReset()
			if stopped {
				a.stopNote = stoppedScanNote(len(reports), len(files))
			}
			a.setBusy(false)
			a.updateSummary()
			if len(reports) == 0 && unchanged > 0 && !stopped {
				a.summary.SetText("Nothing new: every file was checked before and has not changed.")
			}
			a.setStatus(msg)
			a.focusNext()
			if a.closeWhenDone {
				a.mw.Close()
			}
		})
	}()
}

// ---------- clean ----------

func (a *app) clean() {
	if a.busy {
		return
	}
	ticked := a.tickedCount()
	if ticked == 0 {
		a.setStatus("Nothing ticked.")
		return
	}
	o := a.options()
	a.s.save()
	reports := a.reports
	roots := a.scanRoots
	a.cancel.Store(false)
	a.stopNote = ""
	a.setBusy(true)
	a.tabs.SetCurrentIndex(0) // stay on Preview: each row turns into "removed ✓" as it is done
	var todo []*FileReport
	for _, fr := range reports {
		if fr.Result != "" {
			continue
		}
		for _, h := range fr.Hits {
			if h.Remove {
				todo = append(todo, fr)
				break
			}
		}
	}
	a.progress.SetRange(0, max(1, len(todo)))
	a.progress.SetValue(0)
	start := time.Now()
	var handledN atomic.Int64
	var current atomic.Value
	current.Store("")
	tk := a.startTicker(func() {
		a.progress.SetValue(int(handledN.Load()))
		a.setStatus(workMessage("Cleaning", int(handledN.Load()), len(todo), current.Load().(string), time.Since(start)))
	})

	go func() {
		defer a.workerRecover()
		defer tk.stop()
		if o.Overwrite {
			o.Undo = newUndoWriter(time.Now())
			defer o.Undo.close()
		}
		lw := &logWriter{emit: tk.append}
		lw.Printf("\n%s\n", header(modeName(o)))
		var fixed []string
		var cues, errs int
		curRoot := ""
		one := func(fr *FileReport) (int, error) {
			current.Store(fr.Path) // the file whose save started last
			n, err := CleanFile(fr, o)
			handledN.Add(1)
			return n, err
		}
		handled := cleanFiles(todo, cleanWorkers, one, a.cancel.Load, func(i int, r cleaned) {
			fr, n, err := todo[i], r.n, r.err
			if r := rootOf(roots, fr.Path); r != curRoot {
				curRoot = r
				lw.Printf("== %s\n", r)
			}
			rel := relName(roots, fr.Path)
			if err != nil {
				errs++
				lw.Printf("  ERROR  %s: %v\n", rel, err)
			} else {
				cues += n
				fixed = append(fixed, fmt.Sprintf("%s  [%d promo cue(s) removed]", fr.Path, n))
				lw.Printf("  FIXED  %s  [%d promo cue(s) removed]\n", rel, n)
				if !o.Overwrite {
					lw.Printf("         saved as %s\n", filepath.Base(fr.SavedAs))
				}
			}
			f, cerr := fr, err
			a.mw.Synchronize(func() {
				// table state is only touched on the UI thread
				switch {
				case cerr != nil && finalErr(cerr):
					// the file changed, is read-only or failed the safety check: rows stay locked until a new scan
					f.Result = "error"
					f.LastErr = ""
					for _, h := range f.Hits {
						h.State = "error: " + cerr.Error()
					}
				case cerr != nil:
					// network, lock or disk problem: nothing was changed, the rows stay ticked for a retry
					f.LastErr = cerr.Error()
				default:
					f.LastErr = ""
					f.Result = "fixed"
					for _, h := range f.Hits {
						switch {
						case h.Remove && o.Overwrite:
							h.State = "removed ✓"
						case h.Remove:
							h.State = "removed in .clean copy ✓"
						default:
							h.State = "kept"
						}
					}
				}
			})
		})
		stopped := handled < len(todo)
		if stopped {
			lw.Printf("  STOPPED by user, %d file(s) left untouched\n", len(todo)-handled)
		}
		// summary in the same shape as v0.1
		var checks []string
		checkFiles := map[*FileReport]bool{}
		skipped := 0
		for _, fr := range reports {
			if fr.Skipped != "" || fr.Err != nil {
				skipped++
			}
			for _, h := range fr.Hits {
				if !h.Remove {
					checks = append(checks, fmt.Sprintf("  %s  #%d %s  %s  [%s]", fr.Path, h.Cue.Index+1, h.Cue.Time, short(h.Cue.Text, 80), h.Reason))
					checkFiles[fr] = true
				}
			}
		}
		lw.Printf("\n\n================ SUMMARY — SRT Cleaner v%s ================\n\n", appVersion)
		lw.Printf("FIXED — %d files, %d promo cues removed\n", len(fixed), cues)
		for _, f := range fixed {
			lw.Printf("  %s\n", f)
		}
		lw.Printf("\nCHECK — %d cues left in %d files (NOT changed; review by eye)\n", len(checks), len(checkFiles))
		for _, c := range checks {
			lw.Printf("%s\n", c)
		}
		if errs > 0 {
			lw.Printf("\nERRORS — %d file(s) could not be written (see above)\n", errs)
		}
		lw.Printf("\n%d subtitle files scanned, %d skipped.\n", len(reports), skipped)
		done := cleanMessage(cleanResult{Done: handled, Todo: len(todo), Fixed: len(fixed), Cues: cues, Errors: errs, Unticked: len(checks), Stopped: stopped})
		lw.Printf("%s\n", done)
		if o.Undo != nil {
			o.Undo.close()
			pruneUndo(undoKeepRuns, undoKeepSize)
		}
		saved := lw.save()
		tk.stop()
		a.mw.Synchronize(func() {
			tk.flush()
			a.progress.SetValue(handled)
			a.model.PublishRowsReset()
			if stopped {
				a.stopNote = fmt.Sprintf("Clean stopped: %d of %d file(s) done, the rest untouched", handled, len(todo))
			}
			a.setBusy(false)
			a.updateSummary()
			if saved != "" {
				done += "  Log: " + saved
			}
			a.setStatus(done)
			a.focusNext()
			if a.closeWhenDone {
				a.mw.Close()
			}
		})
	}()
}

// ---------- network browser ----------

// browseNetwork: one dialog, pre-filled with the last server and connected
// automatically. Select one or more shares/folders and press Add (or Enter).
// Double-click goes into a folder. Windows' login box appears if needed.
func (a *app) browseNetwork(server string) {
	var (
		dlg                             *walk.Dialog
		serverCB                        *walk.ComboBox
		locLbl, hintLbl                 *walk.Label
		lb                              *walk.ListBox
		addPB, addHerePB, upPB, closePB *walk.PushButton
		cur                             string // \\server or \\server\share\…
		items                           []string
		loading, closed                 bool
		dm                              = &rootsModel{}
		servers                         = append([]string{}, a.s.Servers...)
	)
	depth := func(p string) int { return len(strings.Split(strings.Trim(p, `\`), `\`)) } // 1 = server
	var load func(path string)                                                           // it calls itself after a login
	load = func(path string) {
		if loading {
			return
		}
		loading = true
		lb.SetEnabled(false)
		hintLbl.SetText("Opening " + path + " …")
		go func() {
			defer a.workerRecover()
			var names []string
			var err error
			list := func() {
				if depth(path) == 1 {
					names, err = listShares(strings.Trim(path, `\`))
				} else {
					names, err = listSubdirs(path)
				}
			}
			list()
			if err != nil && needsLogin(err) {
				ok := make(chan bool, 1)
				dlg.Synchronize(func() {
					if closed {
						ok <- false
						return
					}
					hintLbl.SetText("Windows is asking for your NAS user name and password …")
					cancelled, lerr := promptLogin(uintptr(dlg.Handle()), path)
					if lerr != nil {
						err = lerr
					}
					ok <- !cancelled && lerr == nil
				})
				if <-ok {
					list()
				}
			}
			dlg.Synchronize(func() {
				loading = false
				if closed {
					return
				}
				lb.SetEnabled(true)
				if err != nil {
					hintLbl.SetText("Could not open " + path + ": " + friendlyNetErr(err))
					return
				}
				cur, items = path, names
				lb.SendMessage(win.LB_SETSEL, 0, ^uintptr(0)) // clear selection before the list changes
				dm.items = append([]string{}, names...)
				dm.PublishItemsReset()
				locLbl.SetText(cur)
				upPB.SetEnabled(depth(cur) > 1)
				addHerePB.SetEnabled(depth(cur) > 1)
				if depth(cur) == 1 {
					a.s.rememberServer(strings.Trim(cur, `\`))
					a.s.save()
					hintLbl.SetText(fmt.Sprintf("%d share(s). Select one or more and press Add, or double-click to go inside.", len(names)))
				} else {
					hintLbl.SetText(fmt.Sprintf("%d folder(s). Select and press Add, double-click to go inside, or add this whole folder.", len(names)))
				}
				// nothing is selected until you choose: a preselected first item
				// was easily added by mistake. The keyboard starts at the top.
				if len(names) > 0 {
					lb.SendMessage(win.LB_SETCARETINDEX, 0, 0)
				}
				lb.SetFocus()
			})
		}()
	}
	connectTo := func(name string) {
		if dlg == nil || hintLbl == nil || serverCB == nil || loading || closed {
			return
		}
		srv := strings.Trim(cleanPath(name), `\`)
		if srv == "" {
			hintLbl.SetText("Type the server name or its IP address.")
			return
		}
		load(`\\` + srv)
	}
	connect := func() { connectTo(serverCB.Text()) }
	addSelected := func() {
		if loading {
			return
		}
		if cur == "" || !strings.EqualFold(strings.Split(strings.Trim(cur, `\`), `\`)[0], strings.Split(strings.Trim(cleanPath(serverCB.Text()), `\`), `\`)[0]) {
			connect()
			return
		}
		sel := lb.SelectedIndexes()
		if len(sel) == 0 {
			hintLbl.SetText("Select one or more items first (Ctrl+click for several).")
			return
		}
		n := 0
		for _, i := range sel {
			if i < len(items) && a.addRoot(cur+`\`+items[i]) {
				n++
			}
		}
		if n == 1 {
			a.setStatus("Added " + a.s.Roots[len(a.s.Roots)-1])
		} else {
			a.setStatus(fmt.Sprintf("Added %d network folder(s).", n))
		}
		dlg.Accept()
	}
	err := Dialog{
		AssignTo:      &dlg,
		Title:         "Network / NAS",
		MinSize:       Size{Width: 560, Height: 480},
		Size:          Size{Width: 620, Height: 540},
		Layout:        VBox{},
		DefaultButton: &addPB,
		CancelButton:  &closePB,
		Children: []Widget{
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					Label{Text: "NAS / server:"},
					ComboBox{AssignTo: &serverCB, Editable: true, Model: servers, StretchFactor: 1,
						OnCurrentIndexChanged: a.guard(func() {
							// use the picked entry itself: the edit text is not updated yet
							if i := serverCB.CurrentIndex(); i >= 0 && i < len(servers) {
								connectTo(servers[i])
							}
						})},
					PushButton{Text: "Connect", OnClicked: a.guard(connect)},
				},
			},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					PushButton{AssignTo: &upPB, Text: "▲ Up", Enabled: false, OnClicked: a.guard(func() {
						parts := strings.Split(strings.Trim(cur, `\`), `\`)
						if len(parts) > 1 {
							load(`\\` + strings.Join(parts[:len(parts)-1], `\`))
						}
					})},
					Label{AssignTo: &locLbl, Text: "(not connected)", EllipsisMode: EllipsisPath},
				},
			},
			ListBox{AssignTo: &lb, MultiSelection: true, Model: dm, OnSelectedIndexesChanged: a.guard(func() {
				if loading || cur == "" || lb == nil || hintLbl == nil {
					return
				}
				var paths []string
				for _, i := range lb.SelectedIndexes() {
					if i >= 0 && i < len(items) {
						paths = append(paths, cur+`\`+items[i])
					}
				}
				if len(paths) > 0 {
					hintLbl.SetText("Will add: " + strings.Join(paths, "   "))
				}
			}), OnItemActivated: a.guard(func() {
				i := caretIndex(lb)
				if i >= 0 && i < len(items) {
					load(cur + `\` + items[i])
				}
			})},
			Label{AssignTo: &hintLbl, Text: " ", EllipsisMode: EllipsisEnd},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					PushButton{AssignTo: &addHerePB, Text: "Add this whole folder", Enabled: false, OnClicked: a.guard(func() {
						if cur != "" && depth(cur) > 1 {
							a.addRoot(cur)
							a.setStatus("Added " + cur)
							dlg.Accept()
						}
					})},
					HSpacer{},
					PushButton{AssignTo: &addPB, Text: "Add selected", MinSize: Size{Width: 120}, OnClicked: a.guard(addSelected)},
					PushButton{AssignTo: &closePB, Text: "Close", OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		walk.MsgBox(a.mw, "SRT Cleaner", err.Error(), walk.MsgBoxIconError)
		return
	}
	dlg.Closing().Attach(func(canceled *bool, reason walk.CloseReason) { closed = true })
	serverCB.SetText(server)
	if server != "" {
		load(`\\` + strings.Trim(server, `\`))
	} else {
		hintLbl.SetText("Type the server name or IP address and press Connect.")
	}
	dlg.Run()
	closed = true
}

// caretIndex: the focused item of a multi-selection ListBox (LB_GETCURSEL is not valid there).
func caretIndex(lb *walk.ListBox) int {
	return int(int32(lb.SendMessage(win.LB_GETCARETINDEX, 0, 0)))
}

// ---------- crash safety net ----------

// guard runs a UI handler and turns a panic into a message instead of a crash.
func (a *app) guard(f func()) func() {
	return func() {
		defer func() {
			if r := recover(); r != nil {
				a.reportCrash(r, string(debug.Stack()))
			}
		}()
		f()
	}
}

// workerRecover is deferred at the top of every background goroutine.
func (a *app) workerRecover() {
	if r := recover(); r != nil {
		stack := string(debug.Stack())
		a.mw.Synchronize(func() {
			a.progress.SetMarqueeMode(false)
			a.setBusy(false)
			a.reportCrash(r, stack)
		})
	}
}

func (a *app) reportCrash(r interface{}, stack string) {
	where := ""
	text := fmt.Sprintf("SRT Cleaner v%s  %s\n%v\n\n%s\n", appVersion, time.Now().Format("2006-01-02 15:04:05"), r, stack)
	p := filepath.Join(dataDir(), "srtclean-crash.log")
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		f.WriteString(text)
		f.Close()
		where = p
	}
	walk.MsgBox(a.mw, "SRT Cleaner", fmt.Sprintf("Something went wrong, but the app kept running.\n\n%v\n\nDetails were saved to:\n%s", r, where), walk.MsgBoxIconWarning)
}
