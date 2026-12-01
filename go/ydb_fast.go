package main

/*
#cgo pkg-config: yottadb
#include <libyottadb.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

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
import "unsafe"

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
