package index

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"teledisk/internal/crypto"
)

var dpapiIndexMagic = []byte("TDP1")

var (
	ErrNotFound = errors.New("bulunamadı")
	ErrExists   = errors.New("zaten var")
	ErrIsDir    = errors.New("bu bir klasör")
	ErrNotDir   = errors.New("bu bir klasör değil")
	ErrPerm     = errors.New("izin yok")
	ErrInvalid  = errors.New("geçersiz işlem")
)

type Part struct {
	MsgID int   `json:"msgId"`
	Size  int64 `json:"size"`
}

type Node struct {
	Path  string              `json:"path"`
	Type  string              `json:"type"` // "dir" | "file"
	Size  int64               `json:"size,omitempty"`
	Parts []Part              `json:"parts,omitempty"`
	Enc   *crypto.FileEncMeta `json:"enc,omitempty"`
	MTime int64               `json:"mtime"`
	CTime int64               `json:"ctime"`
}

type Snapshot struct {
	App     string         `json:"app"`
	Version int            `json:"version"`
	Rev     int            `json:"rev"`
	SavedAt int64          `json:"savedAt"`
	Nodes   []Node         `json:"nodes"`
	Meta    map[string]any `json:"meta,omitempty"`
}

type Stats struct {
	Files     int   `json:"files"`
	Dirs      int   `json:"dirs"`
	Bytes     int64 `json:"bytes"`
	Encrypted int   `json:"encrypted"`
}

func Norm(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	var parts []string
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
			continue
		}
		parts = append(parts, seg)
	}
	return "/" + strings.Join(parts, "/")
}

func KeyOf(p string) string { return strings.ToLower(Norm(p)) }

func ParentOf(p string) string {
	n := Norm(p)
	i := strings.LastIndex(n, "/")
	if i <= 0 {
		return "/"
	}
	return n[:i]
}

func BaseOf(p string) string {
	n := Norm(p)
	i := strings.LastIndex(n, "/")
	return n[i+1:]
}

type Store struct {
	mu       sync.RWMutex
	saveMu   sync.Mutex
	file     string
	nodes    map[string]*Node
	children map[string]map[string]struct{}
	rev      int
	meta     map[string]any
	onChange func()
}

func NewStore(file string, onChange func()) *Store {
	s := &Store{file: file, onChange: onChange}
	s.resetLocked()
	return s
}

func (s *Store) resetLocked() {
	s.nodes = make(map[string]*Node)
	s.children = make(map[string]map[string]struct{})
	s.meta = make(map[string]any)
	now := time.Now().UnixMilli()
	s.nodes["/"] = &Node{Path: "/", Type: "dir", MTime: now, CTime: now}
	s.children["/"] = make(map[string]struct{})
}

func (s *Store) Reset() {
	s.mu.Lock()
	s.rev = 0
	s.resetLocked()
	s.mu.Unlock()
}

func (s *Store) Rev() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rev
}

func (s *Store) Load() bool {
	raw, err := os.ReadFile(s.file)
	if err != nil {
		return false
	}
	if bytes.HasPrefix(raw, dpapiIndexMagic) {
		dec, derr := crypto.UnprotectBytes(raw[len(dpapiIndexMagic):])
		if derr != nil {
			return false
		}
		raw = dec
	}
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return false
	}
	s.FromSnapshot(&snap)
	return true
}

func (s *Store) FromSnapshot(snap *Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked()
	s.rev = snap.Rev
	if snap.Meta != nil {
		s.meta = snap.Meta
	}
	nodes := make([]Node, len(snap.Nodes))
	copy(nodes, snap.Nodes)
	sort.Slice(nodes, func(i, j int) bool { return len(nodes[i].Path) < len(nodes[j].Path) })
	for i := range nodes {
		n := nodes[i]
		if n.Path == "/" {
			continue
		}
		s.insertLocked(&n)
	}
}

func (s *Store) ToSnapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	nodes := make([]Node, 0, len(s.nodes))
	for _, n := range s.nodes {
		cp := *n
		if len(n.Parts) > 0 {
			cp.Parts = append([]Part(nil), n.Parts...)
		}
		if n.Enc != nil {
			e := *n.Enc
			cp.Enc = &e
		}
		nodes = append(nodes, cp)
	}
	return Snapshot{
		App:     "teledisk",
		Version: 1,
		Rev:     s.rev,
		SavedAt: time.Now().UnixMilli(),
		Nodes:   nodes,
		Meta:    s.meta,
	}
}

func (s *Store) SaveNow() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	snap := s.ToSnapshot()
	if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	enc, err := crypto.ProtectBytes(data)
	if err != nil {
		return err
	}
	payload := make([]byte, 0, len(dpapiIndexMagic)+len(enc))
	payload = append(payload, dpapiIndexMagic...)
	payload = append(payload, enc...)
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file)
}

func (s *Store) notify() {
	_ = s.SaveNow()
	if s.onChange != nil {
		s.onChange()
	}
}

func (s *Store) insertLocked(n *Node) {
	k := KeyOf(n.Path)
	pk := KeyOf(ParentOf(n.Path))
	if _, ok := s.nodes[pk]; !ok {
		_, _, _ = s.mkdirAllLocked(ParentOf(n.Path))
	}
	s.nodes[k] = n
	if s.children[pk] == nil {
		s.children[pk] = make(map[string]struct{})
	}
	s.children[pk][k] = struct{}{}
	if n.Type == "dir" && s.children[k] == nil {
		s.children[k] = make(map[string]struct{})
	}
}

func (s *Store) mkdirAllLocked(p string) (*Node, bool, error) {
	n := Norm(p)
	if n == "/" {
		return s.nodes["/"], false, nil
	}
	if ex, ok := s.nodes[KeyOf(n)]; ok {
		if ex.Type != "dir" {
			return nil, false, ErrNotDir
		}
		return ex, false, nil
	}
	if _, _, err := s.mkdirAllLocked(ParentOf(n)); err != nil {
		return nil, false, err
	}
	now := time.Now().UnixMilli()
	nd := &Node{Path: n, Type: "dir", MTime: now, CTime: now}
	s.insertLocked(nd)
	return nd, true, nil
}

func (s *Store) MkdirAll(p string) error {
	s.mu.Lock()
	_, created, err := s.mkdirAllLocked(p)
	if err == nil && created {
		s.rev++
	}
	s.mu.Unlock()
	if err == nil && created {
		s.notify()
	}
	return err
}

func (s *Store) Get(p string) *Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.nodes[KeyOf(p)]
	if !ok {
		return nil
	}
	cp := *n
	if len(n.Parts) > 0 {
		cp.Parts = append([]Part(nil), n.Parts...)
	}
	if n.Enc != nil {
		e := *n.Enc
		cp.Enc = &e
	}
	return &cp
}

func (s *Store) List(p string) []Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	set := s.children[KeyOf(p)]
	out := make([]Node, 0, len(set))
	for k := range set {
		if n, ok := s.nodes[k]; ok {
			out = append(out, *n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func (s *Store) Mkdir(p string) error {
	s.mu.Lock()
	n := Norm(p)
	if _, ok := s.nodes[KeyOf(n)]; ok {
		s.mu.Unlock()
		return ErrExists
	}
	parent, ok := s.nodes[KeyOf(ParentOf(n))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return ErrNotFound
	}
	_, _, err := s.mkdirAllLocked(n)
	if err == nil {
		s.rev++
	}
	s.mu.Unlock()
	if err == nil {
		s.notify()
	}
	return err
}

func (s *Store) PutFile(p string, size int64, parts []Part, enc *crypto.FileEncMeta) ([]Part, error) {
	s.mu.Lock()
	n := Norm(p)
	parent, ok := s.nodes[KeyOf(ParentOf(n))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	var oldParts []Part
	now := time.Now().UnixMilli()
	ctime := now
	pathStr := n
	if old, exists := s.nodes[KeyOf(n)]; exists {
		if old.Type == "dir" {
			s.mu.Unlock()
			return nil, ErrIsDir
		}
		oldParts = append([]Part(nil), old.Parts...)
		ctime = old.CTime
		pathStr = old.Path
	}
	nd := &Node{
		Path:  pathStr,
		Type:  "file",
		Size:  size,
		Parts: append([]Part(nil), parts...),
		Enc:   enc,
		MTime: now,
		CTime: ctime,
	}
	s.insertLocked(nd)
	s.rev++
	s.mu.Unlock()
	s.notify()
	return oldParts, nil
}

func (s *Store) removeLocked(p string) ([]Part, error) {
	k := KeyOf(p)
	if k == "/" {
		return nil, ErrPerm
	}
	nd, ok := s.nodes[k]
	if !ok {
		return nil, ErrNotFound
	}
	var removed []Part
	var walk func(key string)
	walk = func(key string) {
		cur, exists := s.nodes[key]
		if !exists {
			return
		}
		if cur.Type == "dir" {
			for ck := range s.children[key] {
				walk(ck)
			}
		} else {
			removed = append(removed, cur.Parts...)
		}
		delete(s.nodes, key)
		delete(s.children, key)
	}
	parentKey := KeyOf(ParentOf(nd.Path))
	walk(k)
	if ch, ok := s.children[parentKey]; ok {
		delete(ch, k)
	}
	return removed, nil
}

func (s *Store) Remove(p string) ([]Part, error) {
	s.mu.Lock()
	removed, err := s.removeLocked(p)
	if err == nil {
		s.rev++
	}
	s.mu.Unlock()
	if err == nil {
		s.notify()
	}
	return removed, err
}

func (s *Store) Move(from, to string, overwrite bool) ([]Part, error) {
	s.mu.Lock()
	if KeyOf(from) == "/" || KeyOf(to) == "/" {
		s.mu.Unlock()
		return nil, ErrPerm
	}
	src, ok := s.nodes[KeyOf(from)]
	if !ok {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	dst := Norm(to)
	if KeyOf(dst) == KeyOf(from) && src.Path == dst {
		s.mu.Unlock()
		return nil, nil
	}
	if strings.HasPrefix(KeyOf(dst)+"/", KeyOf(from)+"/") && KeyOf(dst) != KeyOf(from) {
		s.mu.Unlock()
		return nil, ErrInvalid
	}
	parent, ok := s.nodes[KeyOf(ParentOf(dst))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	var removed []Part
	if _, exists := s.nodes[KeyOf(dst)]; exists && KeyOf(dst) != KeyOf(from) {
		if !overwrite {
			s.mu.Unlock()
			return nil, ErrExists
		}
		var err error
		removed, err = s.removeLocked(dst)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	var items []*Node
	var walk func(key string)
	walk = func(key string) {
		cur := s.nodes[key]
		if cur == nil {
			return
		}
		items = append(items, cur)
		if cur.Type == "dir" {
			for ck := range s.children[key] {
				walk(ck)
			}
		}
	}
	srcKey := KeyOf(from)
	srcPath := src.Path
	walk(srcKey)
	for _, nd := range items {
		delete(s.nodes, KeyOf(nd.Path))
		delete(s.children, KeyOf(nd.Path))
	}
	if ch, ok := s.children[KeyOf(ParentOf(srcPath))]; ok {
		delete(ch, srcKey)
	}
	for _, nd := range items {
		nd.Path = dst + nd.Path[len(srcPath):]
		s.insertLocked(nd)
	}
	s.rev++
	s.mu.Unlock()
	s.notify()
	return removed, nil
}

func (s *Store) Copy(from, to string, overwrite bool) ([]Part, error) {
	s.mu.Lock()
	if KeyOf(from) == "/" || KeyOf(to) == "/" {
		s.mu.Unlock()
		return nil, ErrPerm
	}
	src, ok := s.nodes[KeyOf(from)]
	if !ok {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	dst := Norm(to)
	if KeyOf(dst) == KeyOf(from) {
		s.mu.Unlock()
		return nil, nil
	}
	if strings.HasPrefix(KeyOf(dst)+"/", KeyOf(from)+"/") {
		s.mu.Unlock()
		return nil, ErrInvalid
	}
	parent, ok := s.nodes[KeyOf(ParentOf(dst))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	var removed []Part
	if _, exists := s.nodes[KeyOf(dst)]; exists {
		if !overwrite {
			s.mu.Unlock()
			return nil, ErrExists
		}
		var err error
		removed, err = s.removeLocked(dst)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	srcPath := src.Path
	var items []*Node
	var walk func(key string)
	walk = func(key string) {
		cur := s.nodes[key]
		if cur == nil {
			return
		}
		items = append(items, cur)
		if cur.Type == "dir" {
			for ck := range s.children[key] {
				walk(ck)
			}
		}
	}
	walk(KeyOf(from))
	for _, nd := range items {
		cp := *nd
		cp.Path = dst + nd.Path[len(srcPath):]
		cp.Parts = append([]Part(nil), nd.Parts...)
		if nd.Enc != nil {
			e := *nd.Enc
			cp.Enc = &e
		}
		s.insertLocked(&cp)
	}
	s.rev++
	s.mu.Unlock()
	s.notify()
	return removed, nil
}

func (s *Store) UsedMsgIDs() map[int]struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	used := make(map[int]struct{})
	for _, n := range s.nodes {
		if n.Type == "file" {
			for _, pt := range n.Parts {
				used[pt.MsgID] = struct{}{}
			}
		}
	}
	return used
}

func (s *Store) Stats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var st Stats
	for _, n := range s.nodes {
		if n.Type == "file" {
			st.Files++
			st.Bytes += n.Size
			if n.Enc != nil {
				st.Encrypted++
			}
		} else {
			st.Dirs++
		}
	}
	if st.Dirs > 0 {
		st.Dirs--
	}
	return st
}
