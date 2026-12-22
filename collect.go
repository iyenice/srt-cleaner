package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
)

// listWorkers: how many folders are listed at the same time. Listing is pure
// waiting for the disk or the NAS, so this does not depend on the CPU.
const listWorkers = 8

// listProgress is what the window shows while folders are being listed.
type listProgress struct {
	mu      sync.Mutex
	folders int
	files   int
	current string   // a folder that is being read
	skipped []string // folders left out because of the skip list
}

func (p *listProgress) skip(dir string) {
	if p != nil {
		p.mu.Lock()
		p.skipped = append(p.skipped, dir)
		p.mu.Unlock()
	}
}

// skippedDirs is only complete when collect has returned.
func (p *listProgress) skippedDirs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	sort.Strings(p.skipped)
	return append([]string{}, p.skipped...)
}

func (p *listProgress) get() (folders, files int, current string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.folders, p.files, p.current
}

func (p *listProgress) start(dir string) {
	if p != nil {
		p.mu.Lock()
		p.current = dir
		p.mu.Unlock()
	}
}

func (p *listProgress) done(files int) {
	if p != nil {
		p.mu.Lock()
		p.folders++
		p.files += files
		p.mu.Unlock()
	}
}

// Collect lists subtitle files under the given folders/files.
// Hidden/system files and folders, and macOS "._name" leftovers, are not
// scanned (Explorer doesn't show them either); they are returned in hidden.
func Collect(roots []string, recursive bool, cancel func() bool) (files, hidden []string, errs []error) {
	return collect(roots, recursive, cancel, nil, nil, nil)
}

// collect also reports progress, and puts the size and modified time of every
// file into stamps; the folder listing holds them, so this costs no extra
// request to the NAS. skip names folders to leave out. All may be nil.
func collect(roots []string, recursive bool, cancel func() bool, prog *listProgress, stamps map[string]stamp, skip *skipList) (files, hidden []string, errs []error) {
	seen := map[string]bool{}
	add := func(p string) {
		k := strings.ToLower(filepath.Clean(p))
		if !seen[k] {
			seen[k] = true
			files = append(files, p)
		}
	}
	for _, root := range roots {
		if cancel != nil && cancel() {
			break
		}
		prog.start(root)
		st, err := os.Stat(root)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %v", root, err))
			continue
		}
		if !st.IsDir() {
			if isSubtitle(root) {
				add(root)
				if stamps != nil {
					stamps[root] = stamp{st.Size(), st.ModTime().UnixNano()}
				}
			}
			continue
		}
		l := listTree(root, recursive, cancel, prog, skip)
		for _, f := range l.files {
			add(f.path)
			if f.known && stamps != nil {
				stamps[f.path] = f.stamp
			}
		}
		hidden = append(hidden, l.hidden...)
		errs = append(errs, l.errs...)
	}
	sort.Strings(files)
	sort.Strings(hidden)
	return files, hidden, errs
}

// listing is what was found in one folder, or in a whole tree.
type listing struct {
	files        []found
	hidden, dirs []string
	errs         []error
	fail         string // a panic, passed on to the caller's recover
}

type found struct {
	path  string
	stamp stamp
	known bool // false: size and time could not be read
}

// listTree lists a folder tree, several folders at a time. When cancel reports
// true it returns at once with what it has, without waiting for a slow share.
func listTree(root string, recursive bool, cancel func() bool, prog *listProgress, skip *skipList) listing {
	todo := make(chan string, listWorkers)
	out := make(chan listing, listWorkers) // room for every worker: none is ever stuck after a stop
	defer close(todo)
	for w := 0; w < listWorkers; w++ {
		go func() {
			for dir := range todo {
				out <- listDir(dir, recursive, prog, skip)
			}
		}()
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var all listing
	waiting, open := []string{root}, 0
	for len(waiting) > 0 || open > 0 {
		if cancel != nil && cancel() {
			break
		}
		for len(waiting) > 0 && open < listWorkers {
			last := len(waiting) - 1 // newest first keeps the list of waiting folders short
			todo <- waiting[last]
			waiting = waiting[:last]
			open++
		}
		select {
		case l := <-out:
			open--
			if l.fail != "" {
				panic(l.fail)
			}
			waiting = append(waiting, l.dirs...)
			all.files = append(all.files, l.files...)
			all.hidden = append(all.hidden, l.hidden...)
			all.errs = append(all.errs, l.errs...)
		case <-tick.C: // look at cancel again
		}
	}
	sort.Slice(all.files, func(i, j int) bool { return all.files[i].path < all.files[j].path })
	sort.Slice(all.errs, func(i, j int) bool { return all.errs[i].Error() < all.errs[j].Error() })
	return all
}

// listDir reads one folder.
func listDir(dir string, recursive bool, prog *listProgress, skip *skipList) (l listing) {
	defer func() {
		if e := recover(); e != nil {
			l = listing{fail: fmt.Sprintf("%s: %v\n%s", dir, e, debug.Stack())}
		}
	}()
	prog.start(dir)
	defer func() { prog.done(len(l.files)) }()
	entries, err := os.ReadDir(dir)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %v", dir, err))
		return l
	}
	for _, de := range entries {
		p := filepath.Join(dir, de.Name())
		if de.IsDir() {
			if recursive && !skipDir(de.Name()) && !isHidden(de) {
				if skip.has(p, de.Name()) {
					prog.skip(p)
				} else {
					l.dirs = append(l.dirs, p)
				}
			}
			continue
		}
		if low := strings.ToLower(de.Name()); strings.HasSuffix(low, ".srtclean-old") || strings.HasSuffix(low, ".srtclean-tmp") {
			l.errs = append(l.errs, fmt.Errorf("%s: left over from an interrupted save; check it, then delete it (an -old file may hold the original)", p))
			continue
		}
		if !isSubtitle(p) {
			continue
		}
		// links are not followed: cleaning one would replace the link, not its target
		if strings.HasPrefix(de.Name(), "._") || isHidden(de) || de.Type()&fs.ModeSymlink != 0 {
			l.hidden = append(l.hidden, p)
			continue
		}
		f := found{path: p}
		if fi, err := de.Info(); err == nil {
			f.stamp, f.known = stamp{fi.Size(), fi.ModTime().UnixNano()}, true
		}
		l.files = append(l.files, f)
	}
	return l
}
