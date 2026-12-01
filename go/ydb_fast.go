package main

/*
#cgo pkg-config: yottadb
#include <libyottadb.h>
#include <libydberrors.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#define YDB_OP_MAX_SUBS 16
#define YDB_OP_SUB_CAP  256
#define YDB_OP_VAL_CAP  4096

typedef struct {
	ydb_buffer_t varname;
	ydb_buffer_t subs[YDB_OP_MAX_SUBS];
	ydb_buffer_t val_in;
	ydb_buffer_t val_out;
	char name_buf[64];
	char sub_bufs[YDB_OP_MAX_SUBS][YDB_OP_SUB_CAP];
	char val_in_buf[YDB_OP_VAL_CAP];
	char val_out_buf[YDB_OP_VAL_CAP];
} ydb_op_buf_t;

static ydb_op_buf_t *ydb_op_buf_new(void) {
	ydb_op_buf_t *b = (ydb_op_buf_t *)calloc(1, sizeof(ydb_op_buf_t));
	if (!b) {
		return NULL;
	}
	b->varname.buf_addr = b->name_buf;
	b->varname.len_alloc = (unsigned int)sizeof(b->name_buf);
	for (int i = 0; i < YDB_OP_MAX_SUBS; i++) {
		b->subs[i].buf_addr = b->sub_bufs[i];
		b->subs[i].len_alloc = YDB_OP_SUB_CAP;
	}
	b->val_in.buf_addr = b->val_in_buf;
	b->val_in.len_alloc = YDB_OP_VAL_CAP;
	b->val_out.buf_addr = b->val_out_buf;
	b->val_out.len_alloc = YDB_OP_VAL_CAP;
	return b;
}

// Returns >=0 (byte length) on YDB_OK, -1 on undefined, -2 on INVSTRLEN (needs larger buffer), -3 on error.
static int ydb_op_get(ydb_op_buf_t *b, int subs_used) {
	b->val_out.len_used = 0;
	int st = ydb_get_st(YDB_NOTTP, NULL, &b->varname, subs_used, b->subs, &b->val_out);
	if (st == YDB_OK) {
		return (int)b->val_out.len_used;
	}
	if (st == YDB_ERR_GVUNDEF) {
		return -1;
	}
	if (st == YDB_ERR_INVSTRLEN) {
		return -2;
	}
	return -3;
}

// Combined Get + Exists in a single CGo crossing: sets *exists=1 if node has value or descendants.
static int ydb_op_get_exists(ydb_op_buf_t *b, int subs_used, int *exists) {
	b->val_out.len_used = 0;
	int st = ydb_get_st(YDB_NOTTP, NULL, &b->varname, subs_used, b->subs, &b->val_out);
	if (st == YDB_OK) {
		*exists = 1;
		return (int)b->val_out.len_used;
	}
	if (st == YDB_ERR_GVUNDEF) {
		unsigned int data = 0;
		int dst = ydb_data_st(YDB_NOTTP, NULL, &b->varname, subs_used, b->subs, &data);
		*exists = (dst == YDB_OK && data != YDB_DATA_UNDEF) ? 1 : 0;
		return -1;
	}
	if (st == YDB_ERR_INVSTRLEN) {
		*exists = 1;
		return -2;
	}
	*exists = 0;
	return -3;
}

static int ydb_op_set(ydb_op_buf_t *b, int subs_used) {
	return ydb_set_st(YDB_NOTTP, NULL, &b->varname, subs_used, b->subs, &b->val_in);
}

static int ydb_op_del_tree(ydb_op_buf_t *b, int subs_used) {
	return ydb_delete_st(YDB_NOTTP, NULL, &b->varname, subs_used, b->subs, YDB_DEL_TREE);
}

static int ydb_op_exists(ydb_op_buf_t *b, int subs_used) {
	unsigned int data = 0;
	int st = ydb_data_st(YDB_NOTTP, NULL, &b->varname, subs_used, b->subs, &data);
	if (st != YDB_OK) {
		return -1;
	}
	return data != YDB_DATA_UNDEF ? 1 : 0;
}

typedef struct {
	ydb_buffer_t varname;
	ydb_buffer_t subs[2];
	ydb_buffer_t val_in;
	ydb_buffer_t val_out;
	int subs_used;
	int next_k;
	char name_buf[64];
	char sub0_buf[32];
	char sub1_buf[32];
	char val_in_buf[4096];
	char val_out_buf[4096];
} ydb_fast_ctx_t;

static inline unsigned int fast_u32_to_ascii(char *dst, int val) {
	if (val <= 0) {
		dst[0] = '0';
		return 1;
	}
	char tmp[16];
	unsigned int n = 0;
	unsigned int u = (unsigned int)val;
	while (u > 0) {
		tmp[n++] = (char)('0' + (u % 10));
		u /= 10;
	}
	for (unsigned int i = 0; i < n; i++) {
		dst[i] = tmp[n - 1 - i];
	}
	return n;
}

static ydb_fast_ctx_t *ydb_fast_new(const char *gbl, int gbl_len, int has_sub0, int sub0) {
	ydb_fast_ctx_t *ctx = (ydb_fast_ctx_t *)calloc(1, sizeof(ydb_fast_ctx_t));
	if (!ctx) {
		return NULL;
	}
	if (gbl_len > 63) {
		gbl_len = 63;
	}
	memcpy(ctx->name_buf, gbl, (size_t)gbl_len);
	ctx->varname.buf_addr = ctx->name_buf;
	ctx->varname.len_alloc = (unsigned int)sizeof(ctx->name_buf);
	ctx->varname.len_used = (unsigned int)gbl_len;

	ctx->subs[0].buf_addr = ctx->sub0_buf;
	ctx->subs[0].len_alloc = (unsigned int)sizeof(ctx->sub0_buf);
	ctx->subs[1].buf_addr = ctx->sub1_buf;
	ctx->subs[1].len_alloc = (unsigned int)sizeof(ctx->sub1_buf);

	if (has_sub0) {
		ctx->subs[0].len_used = fast_u32_to_ascii(ctx->sub0_buf, sub0);
		ctx->subs_used = 2;
	} else {
		ctx->subs_used = 1;
	}

	ctx->val_in.buf_addr = ctx->val_in_buf;
	ctx->val_in.len_alloc = (unsigned int)sizeof(ctx->val_in_buf);
	ctx->val_in.len_used = 0;

	ctx->val_out.buf_addr = ctx->val_out_buf;
	ctx->val_out.len_alloc = (unsigned int)sizeof(ctx->val_out_buf);
	ctx->val_out.len_used = 0;

	return ctx;
}

static void ydb_fast_set_payload(ydb_fast_ctx_t *ctx, const char *val, int val_len) {
	if (val_len > (int)sizeof(ctx->val_in_buf)) {
		val_len = (int)sizeof(ctx->val_in_buf);
	}
	memcpy(ctx->val_in_buf, val, (size_t)val_len);
	ctx->val_in.len_used = (unsigned int)val_len;
}

static inline void ydb_fast_set_key(ydb_fast_ctx_t *ctx, int k) {
	int idx = ctx->subs_used - 1;
	ctx->subs[idx].len_used = fast_u32_to_ascii(ctx->subs[idx].buf_addr, k);
}

static int ydb_fast_set_int(ydb_fast_ctx_t *ctx, int k) {
	ydb_fast_set_key(ctx, k);
	return ydb_set_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_in);
}

static int ydb_fast_get_int(ydb_fast_ctx_t *ctx, int k) {
	ydb_fast_set_key(ctx, k);
	ctx->val_out.len_used = 0;
	int status = ydb_get_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_out);
	if (status != YDB_OK) {
		return -1;
	}
	return (int)ctx->val_out.len_used;
}

static int ydb_fast_mixrw_int(ydb_fast_ctx_t *ctx, int k) {
	ydb_fast_set_key(ctx, k);
	int st1 = ydb_set_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_in);
	if (st1 != YDB_OK) {
		return -1;
	}
	ctx->val_out.len_used = 0;
	int st2 = ydb_get_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_out);
	if (st2 != YDB_OK) {
		return -1;
	}
	return (int)ctx->val_out.len_used;
}

static int ydb_fast_batch_mixrw(ydb_fast_ctx_t *ctx, int pairs, int start_k, int stride, int key_space) {
	int k = start_k;
	int idx = ctx->subs_used - 1;
	char *kbuf = ctx->subs[idx].buf_addr;
	int grefs = 0;
	for (int i = 0; i < pairs; i++) {
		ctx->subs[idx].len_used = fast_u32_to_ascii(kbuf, k);
		if (ydb_set_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_in) == YDB_OK) {
			grefs++;
		}
		ctx->val_out.len_used = 0;
		if (ydb_get_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_out) == YDB_OK) {
			grefs++;
		}
		k += stride;
		if (k > key_space) {
			k -= key_space;
		}
	}
	ctx->next_k = k;
	return grefs;
}

static int ydb_fast_batch_get(ydb_fast_ctx_t *ctx, int count, int start_k, int stride, int key_space) {
	int k = start_k;
	int idx = ctx->subs_used - 1;
	char *kbuf = ctx->subs[idx].buf_addr;
	int grefs = 0;
	for (int i = 0; i < count; i++) {
		ctx->subs[idx].len_used = fast_u32_to_ascii(kbuf, k);
		ctx->val_out.len_used = 0;
		if (ydb_get_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_out) == YDB_OK) {
			grefs++;
		}
		k += stride;
		if (k > key_space) {
			k -= key_space;
		}
	}
	ctx->next_k = k;
	return grefs;
}

static int ydb_fast_batch_set(ydb_fast_ctx_t *ctx, int count, int start_k, int stride, int key_space) {
	int k = start_k;
	int idx = ctx->subs_used - 1;
	char *kbuf = ctx->subs[idx].buf_addr;
	int grefs = 0;
	for (int i = 0; i < count; i++) {
		ctx->subs[idx].len_used = fast_u32_to_ascii(kbuf, k);
		if (ydb_set_st(YDB_NOTTP, NULL, &ctx->varname, ctx->subs_used, ctx->subs, &ctx->val_in) == YDB_OK) {
			grefs++;
		}
		k += stride;
		if (k > key_space) {
			k -= key_space;
		}
	}
	ctx->next_k = k;
	return grefs;
}
*/
import "C"
import (
	"fmt"
	"strconv"
	"sync/atomic"
	"unsafe"
)

const (
	ydbOpMaxSubs = 16
	ydbOpSubCap  = 256
	ydbOpValCap  = 4096
)

type directOpBuf struct {
	c          *C.ydb_op_buf_t
	nameSlice  []byte
	subSlices  [ydbOpMaxSubs][]byte
	valInSlice []byte
	valOut     []byte
	lastGbl    string
}

var (
	fastOpBuf atomic.Pointer[directOpBuf]
	opBufChan = make(chan *directOpBuf, 64)
)

func newDirectOpBuf() *directOpBuf {
	c := C.ydb_op_buf_new()
	if c == nil {
		return nil
	}
	b := &directOpBuf{
		c:          c,
		nameSlice:  unsafe.Slice((*byte)(unsafe.Pointer(&c.name_buf[0])), 64),
		valInSlice: unsafe.Slice((*byte)(unsafe.Pointer(&c.val_in_buf[0])), ydbOpValCap),
		valOut:     unsafe.Slice((*byte)(unsafe.Pointer(&c.val_out_buf[0])), ydbOpValCap),
	}
	for i := 0; i < ydbOpMaxSubs; i++ {
		b.subSlices[i] = unsafe.Slice((*byte)(unsafe.Pointer(&c.sub_bufs[i][0])), ydbOpSubCap)
	}
	return b
}

func acquireOpBuf() *directOpBuf {
	if b := fastOpBuf.Swap(nil); b != nil {
		return b
	}
	select {
	case b := <-opBufChan:
		return b
	default:
		return newDirectOpBuf()
	}
}

func releaseOpBuf(b *directOpBuf) {
	if b == nil {
		return
	}
	if fastOpBuf.CompareAndSwap(nil, b) {
		return
	}
	select {
	case opBufChan <- b:
	default:
	}
}

func (b *directOpBuf) setName(gbl string) bool {
	if len(gbl)+1 > 64 {
		return false
	}
	if gbl == b.lastGbl {
		return true
	}
	b.nameSlice[0] = '^'
	copy(b.nameSlice[1:], gbl)
	b.c.varname.len_used = C.uint(len(gbl) + 1)
	b.lastGbl = gbl
	return true
}

func (b *directOpBuf) fillSubsAny(subs []any) bool {
	if len(subs) > ydbOpMaxSubs {
		return false
	}
	for i, v := range subs {
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case int:
			if x >= 0 && x < cachedIntLimit {
				s = cachedIntStr[x]
			} else {
				var tmp [24]byte
				buf := strconv.AppendInt(tmp[:0], int64(x), 10)
				if len(buf) > ydbOpSubCap {
					return false
				}
				copy(b.subSlices[i], buf)
				b.c.subs[i].len_used = C.uint(len(buf))
				continue
			}
		default:
			s = fmt.Sprint(v)
		}
		if len(s) > ydbOpSubCap {
			return false
		}
		copy(b.subSlices[i], s)
		b.c.subs[i].len_used = C.uint(len(s))
	}
	return true
}

func (b *directOpBuf) fillSubsStrings(subs []string) bool {
	if len(subs) > ydbOpMaxSubs {
		return false
	}
	for i, s := range subs {
		if len(s) > ydbOpSubCap {
			return false
		}
		copy(b.subSlices[i], s)
		b.c.subs[i].len_used = C.uint(len(s))
	}
	return true
}

func directGetGlobal(gbl string, subs []any) (string, bool) {
	b := acquireOpBuf()
	if b == nil {
		return "", false
	}
	if !b.setName(gbl) || !b.fillSubsAny(subs) {
		releaseOpBuf(b)
		return "", false
	}
	n := int(C.ydb_op_get(b.c, C.int(len(subs))))
	if n >= 0 {
		val := string(b.valOut[:n])
		releaseOpBuf(b)
		return val, true
	}
	releaseOpBuf(b)
	if n == -1 {
		return "", true // GVUNDEF
	}
	return "", false // INVSTRLEN or error: fall back to yottadb/v2
}

func directGetGlobalWithExistsStrings(gbl string, subs []string) (string, bool, bool) {
	b := acquireOpBuf()
	if b == nil {
		return "", false, false
	}
	if !b.setName(gbl) || !b.fillSubsStrings(subs) {
		releaseOpBuf(b)
		return "", false, false
	}
	var ex C.int
	n := int(C.ydb_op_get_exists(b.c, C.int(len(subs)), &ex))
	if n >= 0 {
		val := string(b.valOut[:n])
		releaseOpBuf(b)
		return val, ex != 0, true
	}
	releaseOpBuf(b)
	if n == -1 {
		return "", ex != 0, true
	}
	return "", false, false
}

func directSetGlobal(gbl, val string, subs []any) bool {
	if len(val) > ydbOpValCap {
		return false
	}
	b := acquireOpBuf()
	if b == nil {
		return false
	}
	if !b.setName(gbl) || !b.fillSubsAny(subs) {
		releaseOpBuf(b)
		return false
	}
	copy(b.valInSlice, val)
	b.c.val_in.len_used = C.uint(len(val))
	st := C.ydb_op_set(b.c, C.int(len(subs)))
	releaseOpBuf(b)
	return st == C.YDB_OK
}

func directSetGlobalStrings(gbl, val string, subs []string) bool {
	if len(val) > ydbOpValCap {
		return false
	}
	b := acquireOpBuf()
	if b == nil {
		return false
	}
	if !b.setName(gbl) || !b.fillSubsStrings(subs) {
		releaseOpBuf(b)
		return false
	}
	copy(b.valInSlice, val)
	b.c.val_in.len_used = C.uint(len(val))
	st := C.ydb_op_set(b.c, C.int(len(subs)))
	releaseOpBuf(b)
	return st == C.YDB_OK
}

func directKillGlobal(gbl string, subs []any) bool {
	b := acquireOpBuf()
	if b == nil {
		return false
	}
	if !b.setName(gbl) || !b.fillSubsAny(subs) {
		releaseOpBuf(b)
		return false
	}
	st := C.ydb_op_del_tree(b.c, C.int(len(subs)))
	releaseOpBuf(b)
	return st == C.YDB_OK
}

func directKillGlobalStrings(gbl string, subs []string) bool {
	b := acquireOpBuf()
	if b == nil {
		return false
	}
	if !b.setName(gbl) || !b.fillSubsStrings(subs) {
		releaseOpBuf(b)
		return false
	}
	st := C.ydb_op_del_tree(b.c, C.int(len(subs)))
	releaseOpBuf(b)
	return st == C.YDB_OK
}

func directGlobalExists(gbl string, subs []any) (bool, bool) {
	b := acquireOpBuf()
	if b == nil {
		return false, false
	}
	if !b.setName(gbl) || !b.fillSubsAny(subs) {
		releaseOpBuf(b)
		return false, false
	}
	r := int(C.ydb_op_exists(b.c, C.int(len(subs))))
	releaseOpBuf(b)
	if r < 0 {
		return false, false
	}
	return r != 0, true
}

// FastCursor wraps a C-allocated set of reusable ydb_buffer_t descriptors for
// zero-allocation direct CGo ydb_get_st / ydb_set_st calls and C-loop batching.
type FastCursor struct {
	ctx *C.ydb_fast_ctx_t
}

// NewFastCursor1 creates a zero-copy cursor targeting single-subscript ^gbl(k).
func NewFastCursor1(gbl string, payload string) *FastCursor {
	if !dbConnected.Load() {
		return nil
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return nil
	}
	name := "^" + gbl
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	ctx := C.ydb_fast_new(cname, C.int(len(name)), 0, 0)
	if ctx == nil {
		return nil
	}
	fc := &FastCursor{ctx: ctx}
	if payload != "" {
		fc.SetPayload(payload)
	}
	return fc
}

// NewFastCursor2 creates a zero-copy cursor targeting two-subscript ^gbl(sub0, k).
func NewFastCursor2(gbl string, sub0 int, payload string) *FastCursor {
	if !dbConnected.Load() {
		return nil
	}
	gbl = normalizeGlobalName(gbl)
	if gbl == "" {
		return nil
	}
	name := "^" + gbl
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	ctx := C.ydb_fast_new(cname, C.int(len(name)), 1, C.int(sub0))
	if ctx == nil {
		return nil
	}
	fc := &FastCursor{ctx: ctx}
	if payload != "" {
		fc.SetPayload(payload)
	}
	return fc
}

// SetPayload copies val into the reusable C input buffer.
func (fc *FastCursor) SetPayload(val string) {
	if fc == nil || fc.ctx == nil || len(val) == 0 {
		return
	}
	cval := C.CString(val)
	defer C.free(unsafe.Pointer(cval))
	C.ydb_fast_set_payload(fc.ctx, cval, C.int(len(val)))
}

// SetInt writes the preloaded payload to subscript k via direct ydb_set_st (0 allocs).
func (fc *FastCursor) SetInt(k int) int {
	return int(C.ydb_fast_set_int(fc.ctx, C.int(k)))
}

// GetInt reads subscript k into the reusable C output buffer via direct ydb_get_st (0 allocs).
// Returns the byte length read, or -1 if undefined/error.
func (fc *FastCursor) GetInt(k int) int {
	return int(C.ydb_fast_get_int(fc.ctx, C.int(k)))
}

// MixRWInt performs Set(k) + Get(k) in a single CGo crossing (2 GREFs, 0 allocs).
func (fc *FastCursor) MixRWInt(k int) int {
	return int(C.ydb_fast_mixrw_int(fc.ctx, C.int(k)))
}

// BatchMixRW executes pairs*(Set+Get) inside a tight C loop (1 CGo crossing, 0 allocs).
func (fc *FastCursor) BatchMixRW(pairs, startK, stride, keySpace int) (nextK int, grefs int) {
	g := C.ydb_fast_batch_mixrw(fc.ctx, C.int(pairs), C.int(startK), C.int(stride), C.int(keySpace))
	return int(fc.ctx.next_k), int(g)
}

// BatchGet executes count ydb_get_st calls inside a tight C loop (1 CGo crossing, 0 allocs).
func (fc *FastCursor) BatchGet(count, startK, stride, keySpace int) (nextK int, grefs int) {
	g := C.ydb_fast_batch_get(fc.ctx, C.int(count), C.int(startK), C.int(stride), C.int(keySpace))
	return int(fc.ctx.next_k), int(g)
}

// BatchSet executes count ydb_set_st calls inside a tight C loop (1 CGo crossing, 0 allocs).
func (fc *FastCursor) BatchSet(count, startK, stride, keySpace int) (nextK int, grefs int) {
	g := C.ydb_fast_batch_set(fc.ctx, C.int(count), C.int(startK), C.int(stride), C.int(keySpace))
	return int(fc.ctx.next_k), int(g)
}

// ValueBytes returns a zero-copy view of the last value read by GetInt / MixRWInt.
// The slice is valid until the next GetInt / MixRWInt / Batch* / Close call.
func (fc *FastCursor) ValueBytes() []byte {
	if fc == nil || fc.ctx == nil || fc.ctx.val_out.len_used == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(fc.ctx.val_out.buf_addr)), int(fc.ctx.val_out.len_used))
}

// Close frees the underlying C buffers.
func (fc *FastCursor) Close() {
	if fc != nil && fc.ctx != nil {
		C.free(unsafe.Pointer(fc.ctx))
		fc.ctx = nil
	}
}
