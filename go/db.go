package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/outrigdev/goid"
	"lang.yottadb.com/go/yottadb/v2"
)

// dbMu is an RWMutex so concurrent database operations execute without mutual
// exclusion while preserving safe init and TestOfflineFallbackResilience toggling.
var (
	dbMu       sync.RWMutex
	importMu   sync.Mutex
	workerMap  sync.Map // used when goid.Get() is fast (Go 1.23-1.25)
	workerPool sync.Pool
	fastGoID   = detectFastGoID()
)

func detectFastGoID() bool {
	v := runtime.Version()
	okVer := strings.HasPrefix(v, "go1.23.") || strings.HasPrefix(v, "go1.24.") || strings.HasPrefix(v, "go1.25.")
	return okVer && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

type ydbWorker struct {
	conn    *yottadb.Conn
	m       *yottadb.MFunctions
	roots   map[string]*yottadb.Node
	wrapped map[string]func(args ...any) (any, error)
}

func newFreshWorker() *ydbWorker {
	// Spawn a short-lived goroutine so yottadb.NewConn() always receives a unique
	// goroutine ID and never trips MultipleConns when populating workerPool.
	ch := make(chan *yottadb.Conn, 1)
	go func() {
		ch <- yottadb.NewConn()
	}()
	c := <-ch
	return &ydbWorker{
		conn:    c,
		roots:   make(map[string]*yottadb.Node, 8),
		wrapped: make(map[string]func(args ...any) (any, error), 8),
	}
}

func registerWorker(c *yottadb.Conn, mf *yottadb.MFunctions) *ydbWorker {
	w := &ydbWorker{
		conn:    c,
		m:       mf,
		roots:   make(map[string]*yottadb.Node, 8),
		wrapped: make(map[string]func(args ...any) (any, error), 8),
	}
	if fastGoID {
		workerMap.Store(goid.Get(), w)
	} else {
		workerPool.Put(w)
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
		w := &ydbWorker{
			conn:    c,
			roots:   make(map[string]*yottadb.Node, 8),
			wrapped: make(map[string]func(args ...any) (any, error), 8),
		}
		workerMap.Store(gid, w)
		return w
	}
	if v := workerPool.Get(); v != nil {
		return v.(*ydbWorker)
	}
	return newFreshWorker()
}

func releaseWorker(w *ydbWorker) {
	if !fastGoID && w != nil {
		workerPool.Put(w)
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

func (w *ydbWorker) node(gbl string, subs ...any) *yottadb.Node {
	r := w.root(gbl)
	if len(subs) == 0 {
		return r
	}
	return r.Index(subs...)
}

// YDBSession provides an exclusively-owned, zero-lock YottaDB handle
// for high-throughput Go loops (cached root Nodes + pre-wrapped M Call-Ins).
type YDBSession struct {
	w *ydbWorker
}

// OpenSession checks connectivity and acquires an exclusive YDBSession.
// Callers should defer s.Close() when done.
func OpenSession() *YDBSession {
	dbMu.RLock()
	ok := conn != nil
	dbMu.RUnlock()
	if !ok {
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
	s.w.node(gbl, subs...).Set(val)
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
	dbMu.RLock()
	defer dbMu.RUnlock()
	return conn != nil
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

func GetGlobal(gbl string, subs ...any) string {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return ""
	}
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		return ""
	}
	w := acquireWorker()
	val := w.node(gbl, subs...).Get()
	releaseWorker(w)
	return val
}

func SetGlobal(gbl string, val string, subs ...any) {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		return
	}
	w := acquireWorker()
	w.node(gbl, subs...).Set(val)
	releaseWorker(w)
}

func KillGlobal(gbl string, subs ...any) {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return
	}
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		return
	}
	w := acquireWorker()
	w.node(gbl, subs...).Kill()
	releaseWorker(w)
}

func GlobalExists(gbl string, subs ...any) bool {
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return false
	}
	dbMu.RLock()
	defer dbMu.RUnlock()
	if conn == nil {
		return false
	}
	w := acquireWorker()
	exists := !w.node(gbl, subs...).HasNone()
	releaseWorker(w)
	return exists
}
