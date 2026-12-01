package main

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/outrigdev/goid"
	"lang.yottadb.com/go/yottadb/v2"
)

const cachedIntLimit = 16384

// dbMu protects DB lifecycle transitions, while dbConnected provides a lock-free
// atomic fast-path guard for hot global operations.
var (
	dbMu         sync.RWMutex
	dbConnected  atomic.Bool
	importMu     sync.Mutex
	workerMap    sync.Map // used when goid.Get() is assembly-accelerated (Go 1.23-1.25)
	fastWorker   atomic.Pointer[ydbWorker]
	workerChan   = make(chan *ydbWorker, 64)
	fastGoID     = detectFastGoID()
	cachedIntStr [cachedIntLimit]string
	cachedIntAny [cachedIntLimit]any
)

func init() {
	for i := 0; i < cachedIntLimit; i++ {
		s := strconv.Itoa(i)
		cachedIntStr[i] = s
		cachedIntAny[i] = s
	}
}

// IntSub returns a pre-boxed string subscript for integers in [0, cachedIntLimit),
// avoiding both strconv.Itoa and interface-boxing heap allocations.
func IntSub(k int) any {
	if k >= 0 && k < cachedIntLimit {
		return cachedIntAny[k]
	}
	return strconv.Itoa(k)
}

func subToStr(v any) string {
	switch x := v.(type) {
	case int:
		if x >= 0 && x < cachedIntLimit {
			return cachedIntStr[x]
		}
		return strconv.Itoa(x)
	case string:
		return x
	default:
		return fmt.Sprint(v)
	}
}

func subToAny(v any) any {
	switch x := v.(type) {
	case int:
		if x >= 0 && x < cachedIntLimit {
			return cachedIntAny[x]
		}
		return strconv.Itoa(x)
	case string:
		return x
	default:
		return fmt.Sprint(v)
	}
}

// detectFastGoID matches yottadb/v2's internal hasFastGoID check: goid v0.3.0
// uses a 1ns assembly getg() on Go 1.23-1.25 amd64/arm64, and falls back to
// runtime.Stack() on Go 1.26+. When false, yottadb/v2 disables per-goroutine
// Conn affinity checks, allowing persistent lock-free worker pooling via
// fastWorker + workerChan without GC eviction.
func detectFastGoID() bool {
	v := runtime.Version()
	okVer := strings.HasPrefix(v, "go1.23.") || strings.HasPrefix(v, "go1.24.") || strings.HasPrefix(v, "go1.25.")
	return okVer && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

type childKey struct {
	gbl string
	sub string
}

type ydbWorker struct {
	conn       *yottadb.Conn
	m          *yottadb.MFunctions
	roots      map[string]*yottadb.Node
	children   map[childKey]*yottadb.Node
	sub1       []any
	lastValStr string
	lastValAny any
	wrapped    map[string]func(args ...any) (any, error)
}

func newWorkerStruct(c *yottadb.Conn, mf *yottadb.MFunctions) *ydbWorker {
	return &ydbWorker{
		conn:     c,
		m:        mf,
		roots:    make(map[string]*yottadb.Node, 8),
		children: make(map[childKey]*yottadb.Node, 16),
		sub1:     make([]any, 1),
		wrapped:  make(map[string]func(args ...any) (any, error), 8),
	}
}

func newFreshWorker() *ydbWorker {
	// Spawn a short-lived goroutine so yottadb.NewConn() always receives a unique
	// goroutine ID and never trips MultipleConns when populating the worker pool.
	ch := make(chan *yottadb.Conn, 1)
	go func() {
		ch <- yottadb.NewConn()
	}()
	c := <-ch
	return newWorkerStruct(c, nil)
}

func registerWorker(c *yottadb.Conn, mf *yottadb.MFunctions) *ydbWorker {
	dbConnected.Store(c != nil)
	w := newWorkerStruct(c, mf)
	if fastGoID {
		workerMap.Store(goid.Get(), w)
	} else {
		releaseWorker(w)
	}
	return w
}

func acquireWorker() *ydbWorker {
	if fastGoID {
		gid := goid.Get()
		if v, ok := workerMap.Load(gid); ok {
			return v.(*ydbWorker)
		}
		c := yottadb.NewConn()
		w := newWorkerStruct(c, nil)
		workerMap.Store(gid, w)
		return w
	}
	if w := fastWorker.Swap(nil); w != nil {
		return w
	}
	select {
	case w := <-workerChan:
		return w
	default:
		return newFreshWorker()
	}
}

func releaseWorker(w *ydbWorker) {
	if !fastGoID && w != nil {
		if fastWorker.CompareAndSwap(nil, w) {
			return
		}
		select {
		case workerChan <- w:
		default:
		}
	}
}

func (w *ydbWorker) ensureM() (*yottadb.MFunctions, error) {
	if w.m != nil {
		return w.m, nil
	}
	if m != nil && m.Table != nil {
		w.m = &yottadb.MFunctions{
			Table: m.Table,
			Conn:  w.conn,
		}
		return w.m, nil
	}
	importMu.Lock()
	defer importMu.Unlock()
	if w.m != nil {
		return w.m, nil
	}
	mf, err := w.conn.Import(mCallTable)
	if err != nil {
		return nil, err
	}
	w.m = mf
	return mf, nil
}

func (w *ydbWorker) callErr(fn string, args ...any) (any, error) {
	if wrapped, ok := w.wrapped[fn]; ok {
		return wrapped(args...)
	}
	mf, err := w.ensureM()
	if err != nil {
		return nil, err
	}
	wrapped := mf.WrapErr(fn)
	w.wrapped[fn] = wrapped
	return wrapped(args...)
}

func (w *ydbWorker) root(gbl string) *yottadb.Node {
	if n, ok := w.roots[gbl]; ok {
		return n
	}
	n := w.conn.Node("^" + gbl)
	w.roots[gbl] = n
	return n
}

func (w *ydbWorker) child1(gbl string, sub0 any) *yottadb.Node {
	s0 := subToStr(sub0)
	ck := childKey{gbl: gbl, sub: s0}
	if n, ok := w.children[ck]; ok {
		return n
	}
	w.sub1[0] = s0
	n := w.root(gbl).Child(w.sub1...)
	if len(w.children) < 1024 {
		w.children[ck] = n
	}
	return n
}

func (w *ydbWorker) indexInt(parent *yottadb.Node, k int) *yottadb.Node {
	w.sub1[0] = IntSub(k)
	return parent.Index(w.sub1...)
}

func (w *ydbWorker) setStr(n *yottadb.Node, val string) {
	if len(val) == len(w.lastValStr) && unsafe.StringData(val) == unsafe.StringData(w.lastValStr) && w.lastValAny != nil {
		n.Set(w.lastValAny)
		return
	}
	w.lastValStr = val
	w.lastValAny = val
	n.Set(w.lastValAny)
}

func (w *ydbWorker) node(gbl string, subs ...any) *yottadb.Node {
	switch len(subs) {
	case 0:
		return w.root(gbl)
	case 1:
		r := w.root(gbl)
		w.sub1[0] = subToAny(subs[0])
		return r.Index(w.sub1...)
	case 2:
		c := w.child1(gbl, subs[0])
		w.sub1[0] = subToAny(subs[1])
		return c.Index(w.sub1...)
	default:
		c := w.child1(gbl, subs[0])
		for i := 1; i < len(subs); i++ {
			w.sub1[0] = subToAny(subs[i])
			c = c.Index(w.sub1...)
		}
		return c
	}
}

// YDBSession provides an exclusively-owned, zero-lock YottaDB handle
// for high-throughput Go loops (cached root Nodes + pre-wrapped M Call-Ins).
type YDBSession struct {
	w *ydbWorker
}

// OpenSession checks connectivity and acquires an exclusive YDBSession.
// Callers should defer s.Close() when done.
func OpenSession() *YDBSession {
	if !dbConnected.Load() {
		return nil
	}
	return &YDBSession{w: acquireWorker()}
}

// Close returns the session's underlying YottaDB connection to the worker pool.
func (s *YDBSession) Close() {
	if s != nil && s.w != nil {
		releaseWorker(s.w)
		s.w = nil
	}
}

// Root returns a cached immutable root *yottadb.Node for ^gbl on this session's Conn.
func (s *YDBSession) Root(gbl string) *yottadb.Node {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return nil
	}
	return s.w.root(gbl)
}

// Child returns a cached immutable 1st-level child *yottadb.Node for ^gbl(sub0).
func (s *YDBSession) Child(gbl string, sub0 any) *yottadb.Node {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return nil
	}
	return s.w.child1(gbl, sub0)
}

// IndexInt indexes a single integer subscript on parent with zero heap allocations.
func (s *YDBSession) IndexInt(parent *yottadb.Node, k int) *yottadb.Node {
	return s.w.indexInt(parent, k)
}

// SetStr sets a string value on n while reusing the boxed interface header when val repeats.
func (s *YDBSession) SetStr(n *yottadb.Node, val string) {
	s.w.setStr(n, val)
}

// Get reads ^gbl(subs...) with zero lock acquisition and mutable Index() reuse.
func (s *YDBSession) Get(gbl string, subs ...any) string {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return ""
	}
	return s.w.node(gbl, subs...).Get()
}

// Set writes ^gbl(subs...)=val with zero lock acquisition and mutable Index() reuse.
func (s *YDBSession) Set(gbl, val string, subs ...any) {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	s.w.setStr(s.w.node(gbl, subs...), val)
}

// CallM invokes an imported MUMPS routine on this session's dedicated Conn.
func (s *YDBSession) CallM(fn string, args ...any) (any, error) {
	return s.w.callErr(fn, args...)
}

// WrapRetInt returns a pre-bound integer-returning Call-In function for tight loops.
func (s *YDBSession) WrapRetInt(fn string) (func(args ...any) int, error) {
	mf, err := s.w.ensureM()
	if err != nil {
		return nil, err
	}
	return mf.WrapRetInt(fn), nil
}

func IsDBConnected() bool {
	return dbConnected.Load()
}

func normalizeGlobalName(gbl string) string {
	if len(gbl) > 0 && gbl[0] != '^' && gbl[0] != ' ' && gbl[len(gbl)-1] != ' ' && gbl[0] != '\t' && gbl[len(gbl)-1] != '\t' {
		return gbl
	}
	gbl = strings.TrimSpace(gbl)
	gbl = strings.TrimPrefix(gbl, "^")
	return gbl
}

// --- LOG Utilities ---

func LogWrite(lvl, msg string) {
	lvl = strings.TrimSpace(lvl)
	if lvl == "" {
		lvl = "INFO"
	}
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		fmt.Printf("[%s] (NO DB) %s\n", lvl, msg)
		return
	}
	w := acquireWorker()
	defer releaseWorker(w)
	if m != nil {
		if _, err := w.callErr("LogWriteM", lvl, msg); err == nil {
			return
		}
	}
	node := w.node("YDBLOGS", lvl)
	id := node.Incr(1)

	w.node("YDBLOGS", lvl, id, "ts").Set(GetDateTime())
	w.node("YDBLOGS", lvl, id, "msg").Set(msg)
	w.node("YDBLOGS", lvl, id, "job").Set(fmt.Sprintf("%d", startTime.Unix()))
}

func LogInfo(msg string) {
	LogWrite("INFO", msg)
}

func LogWarn(msg string) {
	LogWrite("WARN", msg)
}

func LogError(msg string) {
	LogWrite("ERROR", msg)
}

func ReadLogs(lvl string, count int) string {
	lvl = strings.TrimSpace(lvl)
	if lvl == "" || count <= 0 {
		return ""
	}
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		return ""
	}
	w := acquireWorker()
	defer releaseWorker(w)
	if m != nil {
		if v, err := w.callErr("LogReadM", lvl, count); err == nil && v != nil {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	idVal := w.node("YDBLOGS", lvl).Get()
	if idVal == "" {
		return ""
	}

	var id int
	fmt.Sscanf(idVal, "%d", &id)

	var res strings.Builder
	start := id - count + 1
	if start < 1 {
		start = 1
	}

	for i := id; i >= start; i-- {
		ts := w.node("YDBLOGS", lvl, i, "ts").Get()
		msg := w.node("YDBLOGS", lvl, i, "msg").Get()
		res.WriteString(fmt.Sprintf("%s [%s] %s\n", lvl, ts, msg))
	}

	return res.String()
}

func GetLogStats() string {
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		return ""
	}
	w := acquireWorker()
	defer releaseWorker(w)
	if m != nil {
		if v, err := w.callErr("LogStatsM"); err == nil && v != nil {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	var res strings.Builder
	node := w.root("YDBLOGS")

	for _, lvl := range node.Children() {
		count := w.node("YDBLOGS", lvl).Get()
		res.WriteString(fmt.Sprintf("%s:%s;", lvl, count))
	}

	return res.String()
}

func ClearLogs(lvl string) {
	lvl = strings.TrimSpace(lvl)
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		return
	}
	w := acquireWorker()
	defer releaseWorker(w)
	if m != nil {
		if _, err := w.callErr("LogClearM", lvl); err == nil {
			return
		}
	}
	if lvl == "" {
		w.root("YDBLOGS").Kill()
	} else {
		w.node("YDBLOGS", lvl).Kill()
	}
}

// --- DATA Utilities ---

func getGlobalSlow(gbl string, subs []any) string {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return ""
	}
	w := acquireWorker()
	val := w.node(gbl, subs...).Get()
	releaseWorker(w)
	return val
}

func GetGlobal(gbl string, subs ...any) string {
	if !dbConnected.Load() {
		return ""
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return ""
	}
	if val, ok := directGetGlobal(gbl, subs); ok {
		return val
	}
	return getGlobalSlow(gbl, subs)
}

func GetGlobalWithExistsStrings(gbl string, subs []string) (string, bool) {
	if !dbConnected.Load() {
		return "", false
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return "", false
	}
	if val, exists, ok := directGetGlobalWithExistsStrings(gbl, subs); ok {
		return val, exists
	}
	anySubs := make([]any, len(subs))
	for i, s := range subs {
		anySubs[i] = s
	}
	return getGlobalSlow(gbl, anySubs), GlobalExists(gbl, anySubs...)
}

func setGlobalSlow(gbl, val string, subs []any) {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	w := acquireWorker()
	w.setStr(w.node(gbl, subs...), val)
	releaseWorker(w)
}

func SetGlobal(gbl string, val string, subs ...any) {
	if !dbConnected.Load() {
		return
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	if directSetGlobal(gbl, val, subs) {
		return
	}
	setGlobalSlow(gbl, val, subs)
}

func SetGlobalStrings(gbl, val string, subs []string) {
	if !dbConnected.Load() {
		return
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	if directSetGlobalStrings(gbl, val, subs) {
		return
	}
	anySubs := make([]any, len(subs))
	for i, s := range subs {
		anySubs[i] = s
	}
	setGlobalSlow(gbl, val, anySubs)
}

func KillGlobal(gbl string, subs ...any) {
	if !dbConnected.Load() {
		return
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	if directKillGlobal(gbl, subs) {
		return
	}
	w := acquireWorker()
	w.node(gbl, subs...).Kill()
	releaseWorker(w)
}

func KillGlobalStrings(gbl string, subs []string) {
	if !dbConnected.Load() {
		return
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	if directKillGlobalStrings(gbl, subs) {
		return
	}
	anySubs := make([]any, len(subs))
	for i, s := range subs {
		anySubs[i] = s
	}
	w := acquireWorker()
	w.node(gbl, anySubs...).Kill()
	releaseWorker(w)
}

func GlobalExists(gbl string, subs ...any) bool {
	if !dbConnected.Load() {
		return false
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return false
	}
	if exists, ok := directGlobalExists(gbl, subs); ok {
		return exists
	}
	w := acquireWorker()
	exists := !w.node(gbl, subs...).HasNone()
	releaseWorker(w)
	return exists
}
