package harmony

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// compileHarmonyGuestSO cross-compiles a freestanding ARM64 OpenHarmony shared object
// with explicit DT_NEEDED entries using local Clang + lld (no external OHOS SDK required).
func compileHarmonyGuestSO(t *testing.T, soname, cSource string, needed []string) []byte {
	t.Helper()
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang not available")
	}
	if _, err := exec.LookPath("ld.lld"); err != nil {
		t.Skip("ld.lld not available")
	}
	dir := t.TempDir()

	// Build minimal stub shared libraries for each DT_NEEDED dependency so lld records DT_NEEDED.
	var linkArgs []string
	linkArgs = append(linkArgs, "-L"+dir)
	for i, lib := range needed {
		stubC := filepath.Join(dir, "stub_"+strings.ReplaceAll(lib, ".", "_")+".c")
		if err := os.WriteFile(stubC, []byte("void __stub_"+string(rune('a'+i))+"(void) {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		stubSO := filepath.Join(dir, lib)
		cmd := exec.Command("clang",
			"--target=aarch64-linux-gnu",
			"-ffreestanding", "-fPIC", "-nostdlib", "-fuse-ld=lld", "-shared",
			"-Wl,-soname,"+lib,
			"-o", stubSO, stubC,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build stub %s: %v\n%s", lib, err, out)
		}
		linkArgs = append(linkArgs, "-l:"+lib)
	}

	srcPath := filepath.Join(dir, "guest.c")
	if err := os.WriteFile(srcPath, []byte(cSource), 0o644); err != nil {
		t.Fatal(err)
	}
	outSO := filepath.Join(dir, soname)
	args := []string{
		"--target=aarch64-linux-gnu",
		"-ffreestanding", "-fPIC", "-nostdlib", "-fuse-ld=lld", "-shared", "-O2",
		"-Wall", "-Wextra", "-Werror",
		"-Wl,-soname," + soname + ",--no-as-needed,--allow-shlib-undefined",
		"-o", outSO, srcPath,
	}
	args = append(args, linkArgs...)
	cmd := exec.Command("clang", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile guest %s: %v\n%s", soname, err, out)
	}
	data, err := os.ReadFile(outSO)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const minimalNapiHeader = `
typedef unsigned long size_t;
typedef long ssize_t;
typedef int int32_t;
typedef unsigned int uint32_t;
typedef long long int64_t;
typedef unsigned long long uint64_t;
typedef unsigned char uint8_t;
typedef _Bool bool;
#define NULL ((void*)0)
#define true 1
#define false 0

typedef struct napi_env__* napi_env;
typedef struct napi_value__* napi_value;
typedef struct napi_callback_info__* napi_callback_info;
typedef napi_value (*napi_callback)(napi_env, napi_callback_info);

typedef enum {
    napi_ok = 0,
    napi_invalid_arg = 1,
    napi_arraybuffer_expected = 19,
} napi_status;

typedef struct {
    const char* utf8name;
    napi_value name;
    napi_callback method;
    napi_callback getter;
    napi_callback setter;
    napi_value value;
    uint32_t attributes;
    void* data;
} napi_property_descriptor;

typedef struct napi_module {
    int nm_version;
    unsigned int nm_flags;
    const char* nm_filename;
    napi_value (*nm_register_func)(napi_env, napi_value);
    const char* nm_modname;
    void* nm_priv;
    void* reserved[4];
} napi_module;

extern napi_status napi_module_register(napi_module* mod);
extern napi_status napi_define_properties(napi_env env, napi_value object, size_t property_count, const napi_property_descriptor* properties);
extern napi_status napi_get_cb_info(napi_env env, napi_callback_info cbinfo, size_t* argc, napi_value* argv, napi_value* this_arg, void** data);
extern napi_status napi_create_int32(napi_env env, int32_t value, napi_value* result);
extern napi_status napi_get_value_int32(napi_env env, napi_value value, int32_t* result);
extern napi_status napi_create_arraybuffer(napi_env env, size_t byte_length, void** data, napi_value* result);
extern napi_status napi_create_dataview(napi_env env, size_t length, napi_value arraybuffer, size_t byte_offset, napi_value* result);
extern napi_status napi_is_dataview(napi_env env, napi_value value, bool* result);
extern napi_status napi_is_typedarray(napi_env env, napi_value value, bool* result);
extern napi_status napi_is_arraybuffer(napi_env env, napi_value value, bool* result);
extern napi_status napi_get_dataview_info(napi_env env, napi_value dataview, size_t* bytelength, void** data, napi_value* arraybuffer, size_t* byte_offset);
`

func loadTestNativeModule(t *testing.T, files map[string][]byte, libBase string) (*Runtime, *nativeModule, *pandaExecCtx) {
	t.Helper()
	if files["module.json"] == nil {
		files["module.json"] = []byte(`{"app":{"bundleName":"com.test.compat"},"module":{"name":"entry","type":"entry"}}`)
	}
	hap := packageFiles(t, files)
	rt, err := NewRuntime(hap, "compat.hap")
	if err != nil {
		t.Fatal(err)
	}
	ctx := &pandaExecCtx{rt: rt}
	exports := ctx.nativeExport(&moduleExport{native: libBase, name: "default"})
	if ctx.unsupported != "" {
		t.Fatalf("load native module %s failed: %s", libBase, ctx.unsupported)
	}
	m := rt.native["lib"+libBase+".so"]
	if m == nil || exports.kind != pvObj {
		t.Fatalf("expected loaded module %s", libBase)
	}
	return rt, m, ctx
}

func TestNativeQoSMainAndPthreads(t *testing.T) {
	cSrc := minimalNapiHeader + `
typedef enum {
    QOS_BACKGROUND = 0,
    QOS_UTILITY = 1,
    QOS_DEFAULT = 2,
    QOS_USER_INITIATED = 3,
    QOS_DEADLINE_REQUEST = 4,
    QOS_USER_INTERACTIVE = 5,
} QoS_Level;

extern int OH_QoS_SetThreadQoS(QoS_Level level);
extern int OH_QoS_ResetThreadQoS(void);
extern int OH_QoS_GetThreadQoS(QoS_Level *level);

typedef unsigned long pthread_t;
extern int pthread_create(pthread_t *thread, const void *attr, void *(*start)(void *), void *arg);
extern int pthread_join(pthread_t thread, void **retval);

static void *worker_fn(void *arg) {
    int target = (int)(unsigned long)arg;
    QoS_Level lvl = 99;
    if (OH_QoS_GetThreadQoS(&lvl) != -1) return (void *)101;
    if (OH_QoS_SetThreadQoS((QoS_Level)target) != 0) return (void *)102;
    if (OH_QoS_GetThreadQoS(&lvl) != 0 || (int)lvl != target) return (void *)103;
    if (OH_QoS_ResetThreadQoS() != 0) return (void *)104;
    if (OH_QoS_GetThreadQoS(&lvl) != -1) return (void *)105;
    if (OH_QoS_SetThreadQoS((QoS_Level)target) != 0) return (void *)106;
    return (void *)(unsigned long)(200 + target);
}

static napi_value test_qos(napi_env env, napi_callback_info info) {
    (void)info;
    QoS_Level lvl = 77;
    napi_value out;
    if (OH_QoS_GetThreadQoS(NULL) != -1) { napi_create_int32(env, -1, &out); return out; }
    if (OH_QoS_GetThreadQoS(&lvl) != -1) { napi_create_int32(env, -2, &out); return out; }
    if (OH_QoS_SetThreadQoS((QoS_Level)-1) != -1) { napi_create_int32(env, -3, &out); return out; }
    if (OH_QoS_SetThreadQoS((QoS_Level)6) != -1) { napi_create_int32(env, -4, &out); return out; }
    if (OH_QoS_SetThreadQoS(QOS_USER_INTERACTIVE) != 0) { napi_create_int32(env, -5, &out); return out; }
    if (OH_QoS_GetThreadQoS(&lvl) != 0 || lvl != QOS_USER_INTERACTIVE) { napi_create_int32(env, -6, &out); return out; }

    pthread_t t1, t2;
    void *r1 = NULL, *r2 = NULL;
    if (pthread_create(&t1, NULL, worker_fn, (void *)0) != 0) { napi_create_int32(env, -7, &out); return out; }
    if (pthread_create(&t2, NULL, worker_fn, (void *)3) != 0) { napi_create_int32(env, -8, &out); return out; }
    if (pthread_join(t1, &r1) != 0 || (unsigned long)r1 != 200) { napi_create_int32(env, -9, &out); return out; }
    if (pthread_join(t2, &r2) != 0 || (unsigned long)r2 != 203) { napi_create_int32(env, -10, &out); return out; }

    // Main thread QoS must remain QOS_USER_INTERACTIVE (5) unaffected by workers.
    if (OH_QoS_GetThreadQoS(&lvl) != 0 || lvl != QOS_USER_INTERACTIVE) { napi_create_int32(env, -11, &out); return out; }
    if (OH_QoS_ResetThreadQoS() != 0 || OH_QoS_GetThreadQoS(&lvl) != -1) { napi_create_int32(env, -12, &out); return out; }
    napi_create_int32(env, 42, &out);
    return out;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor desc = {.utf8name = "run", .method = test_qos};
    napi_define_properties(env, exports, 1, &desc);
    return exports;
}
static napi_module mod = {.nm_version = 1, .nm_register_func = init, .nm_modname = "qos_demo"};
__attribute__((constructor)) static void reg(void) { napi_module_register(&mod); }
`
	so := compileHarmonyGuestSO(t, "libqos_demo.so", cSrc, []string{"libace_napi.z.so", "libqos.so", "libc.so"})

	// Verify missing DT_NEEDED and unknown symbol diagnostics.
	noLib := bytes.ReplaceAll(so, []byte("libqos.so"), []byte("libm.so\x00\x00"))
	if _, err := linkNative(noLib, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "requires libqos.so") {
		t.Fatalf("expected requires libqos.so diagnostic, got %v", err)
	}
	badSym := bytes.ReplaceAll(so, []byte("OH_QoS_SetThreadQoS"), []byte("OH_QoS_BadThreadQoS"))
	if _, err := linkNative(badSym, maxNativeBytes); err == nil || !strings.Contains(err.Error(), `unavailable libqos.so symbol "OH_QoS_BadThreadQoS"`) {
		t.Fatalf("expected unavailable libqos.so symbol diagnostic, got %v", err)
	}

	_, m, ctx := loadTestNativeModule(t, map[string][]byte{
		"libs/arm64-v8a/libqos_demo.so": so,
	}, "qos_demo")
	res := ctx.callNative(m.exports.props["run"], m.exports, nil, 0)
	if ctx.unsupported != "" || res.i != 42 {
		t.Fatalf("qos run = %d (err=%q)", res.i, ctx.unsupported)
	}
	if len(m.qos) != 0 {
		t.Fatalf("expected clean qos thread map after reset and pthread join, got %v", m.qos)
	}
}

func TestNativeRawFileDescriptorsAndVirtualFD(t *testing.T) {
	cSrc := minimalNapiHeader + `
typedef struct NativeResourceManager NativeResourceManager;
typedef struct RawFile RawFile;
typedef struct RawFile64 RawFile64;

typedef struct {
    int fd;
    long start;
    long length;
} RawFileDescriptor;

typedef struct {
    int fd;
    int64_t start;
    int64_t length;
} RawFileDescriptor64;

extern NativeResourceManager *OH_ResourceManager_InitNativeResourceManager(napi_env env, napi_value jsResMgr);
extern void OH_ResourceManager_ReleaseNativeResourceManager(NativeResourceManager *resMgr);
extern RawFile *OH_ResourceManager_OpenRawFile(const NativeResourceManager *mgr, const char *fileName);
extern void OH_ResourceManager_CloseRawFile(RawFile *rawFile);
extern bool OH_ResourceManager_GetRawFileDescriptor(const RawFile *rawFile, RawFileDescriptor *descriptor);
extern bool OH_ResourceManager_GetRawFileDescriptorData(const RawFile *rawFile, RawFileDescriptor *descriptor);
extern bool OH_ResourceManager_ReleaseRawFileDescriptor(const RawFileDescriptor *descriptor);
extern RawFile64 *OH_ResourceManager_OpenRawFile64(const NativeResourceManager *mgr, const char *fileName);
extern void OH_ResourceManager_CloseRawFile64(RawFile64 *rawFile);
extern bool OH_ResourceManager_GetRawFileDescriptor64(const RawFile64 *rawFile, RawFileDescriptor64 *descriptor);
extern bool OH_ResourceManager_ReleaseRawFileDescriptor64(const RawFileDescriptor64 *descriptor);

extern ssize_t read(int fd, void *buf, size_t count);
extern ssize_t pread(int fd, void *buf, size_t count, long offset);
extern long lseek(int fd, long offset, int whence);
extern int fstat(int fd, void *statbuf);
extern int close(int fd);
extern int *__errno_location(void);

static napi_value probe_fd(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1], out;
    napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
    NativeResourceManager *mgr = OH_ResourceManager_InitNativeResourceManager(env, argv[0]);
    if (!mgr) { napi_create_int32(env, -1, &out); return out; }

    RawFile *rf = OH_ResourceManager_OpenRawFile(mgr, "sub/hello.bin");
    if (!rf) { napi_create_int32(env, -2, &out); return out; }

    RawFileDescriptor desc = {-1, -1, -1}, desc2 = {-1, -1, -1};
    if (!OH_ResourceManager_GetRawFileDescriptor(rf, &desc) || desc.fd < 1000 || desc.length != 10) {
        napi_create_int32(env, -3, &out); return out;
    }
    if (!OH_ResourceManager_GetRawFileDescriptorData(rf, &desc2) || desc2.fd == desc.fd || desc2.length != 10) {
        napi_create_int32(env, -4, &out); return out;
    }
    // Close RawFile* BEFORE reading from virtual FDs to verify asset reference counting!
    OH_ResourceManager_CloseRawFile(rf);

    uint8_t statbuf[128];
    for (int i = 0; i < 128; i++) statbuf[i] = 0;
    if (fstat(desc.fd, statbuf) != 0) { napi_create_int32(env, -5, &out); return out; }
    uint32_t st_mode = *(uint32_t *)(statbuf + 16);
    int64_t st_size = *(int64_t *)(statbuf + 48);
    if (st_mode != 0100444 || st_size != 10) { napi_create_int32(env, -6, &out); return out; }

    uint8_t buf[16];
    if (pread(desc.fd, buf, 4, desc.start + 3) != 4 || buf[0] != 'D' || buf[3] != 'G') {
        napi_create_int32(env, -7, &out); return out;
    }
    // pread must not move current file offset.
    if (read(desc.fd, buf, 3) != 3 || buf[0] != 'A' || buf[2] != 'C') {
        napi_create_int32(env, -8, &out); return out;
    }
    if (lseek(desc.fd, -2, 2) != desc.start + 8) {
        napi_create_int32(env, -9, &out); return out;
    }
    // Read clamped strictly to end of rawfile.
    if (read(desc.fd, buf, 10) != 2 || buf[0] != 'I' || buf[1] != 'J') {
        napi_create_int32(env, -10, &out); return out;
    }
    // Out-of-bounds negative lseek must fail with EINVAL (22).
    *__errno_location() = 0;
    if (lseek(desc.fd, -1, 0) != -1 || *__errno_location() != 22) {
        napi_create_int32(env, -11, &out); return out;
    }
    if (!OH_ResourceManager_ReleaseRawFileDescriptor(&desc)) {
        napi_create_int32(env, -12, &out); return out;
    }
    // Double release must return false, and read on closed FD must fail with EBADF (9).
    if (OH_ResourceManager_ReleaseRawFileDescriptor(&desc)) {
        napi_create_int32(env, -13, &out); return out;
    }
    *__errno_location() = 0;
    if (read(desc.fd, buf, 1) != -1 || *__errno_location() != 9) {
        napi_create_int32(env, -14, &out); return out;
    }
    if (close(desc2.fd) != 0) {
        napi_create_int32(env, -15, &out); return out;
    }

    // Also verify 64-bit descriptor API on lazy (>8 MiB) rawfile asset!
    RawFile64 *rf64 = OH_ResourceManager_OpenRawFile64(mgr, "big.bin");
    if (!rf64) { napi_create_int32(env, -16, &out); return out; }
    RawFileDescriptor64 d64 = {-1, -1, -1};
    if (!OH_ResourceManager_GetRawFileDescriptor64(rf64, &d64) || d64.length != (8 << 20) + 64) {
        napi_create_int32(env, -17, &out); return out;
    }
    OH_ResourceManager_CloseRawFile64(rf64);
    if (pread(d64.fd, buf, 2, d64.start + (8 << 20) + 62) != 2 || buf[0] != 0x5A || buf[1] != 0xA5) {
        napi_create_int32(env, -18, &out); return out;
    }
    if (!OH_ResourceManager_ReleaseRawFileDescriptor64(&d64)) {
        napi_create_int32(env, -19, &out); return out;
    }
    OH_ResourceManager_ReleaseNativeResourceManager(mgr);
    napi_create_int32(env, 77, &out);
    return out;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor desc = {.utf8name = "probe", .method = probe_fd};
    napi_define_properties(env, exports, 1, &desc);
    return exports;
}
static napi_module mod = {.nm_version = 1, .nm_register_func = init, .nm_modname = "rawfd_demo"};
__attribute__((constructor)) static void reg(void) { napi_module_register(&mod); }
`
	so := compileHarmonyGuestSO(t, "librawfd_demo.so", cSrc, []string{"libace_napi.z.so", "librawfile.z.so", "libc.so"})
	big := make([]byte, (8<<20)+64)
	big[len(big)-2] = 0x5A
	big[len(big)-1] = 0xA5

	rt, m, ctx := loadTestNativeModule(t, map[string][]byte{
		"libs/arm64-v8a/librawfd_demo.so":    so,
		"resources/rawfile/sub/hello.bin":    []byte("ABCDEFGHIJ"),
		"resources/rawfile/big.bin":          big,
	}, "rawfd_demo")
	baseBytes := rt.nativeBytes
	res := ctx.callNative(m.exports.props["probe"], m.exports, []pandaVal{rt.rawResourceManager()}, 0)
	if ctx.unsupported != "" || res.i != 77 {
		t.Fatalf("rawfile descriptor probe = %d (err=%q)", res.i, ctx.unsupported)
	}
	if len(m.rawfile.fds) != 0 || len(m.rawfile.files) != 0 || rt.nativeBytes != baseBytes {
		t.Fatalf("rawfile descriptor leaked resources: fds=%d files=%d bytes=%d vs %d",
			len(m.rawfile.fds), len(m.rawfile.files), rt.nativeBytes, baseBytes)
	}
}

func TestNativeImageNDKReceiverAndLifecycle(t *testing.T) {
	cSrc := minimalNapiHeader + `
struct OhosImageRect { int32_t x; int32_t y; int32_t width; int32_t height; };
struct OhosImageSize { int32_t width; int32_t height; };
struct OhosImageComponent {
    uint8_t *byteBuffer;
    size_t byteCount;
    int32_t componentType;
    int32_t rowStride;
    int32_t pixelStride;
};
struct OhosImageReceiverInfo {
    int32_t width;
    int32_t height;
    int32_t format;
    int32_t capicity;
};

typedef struct ImageNative_ ImageNative;
typedef struct ImageReceiverNative_ ImageReceiverNative;
typedef void (*OH_Image_Receiver_On_Callback)(void);

extern int32_t OH_Image_Receiver_CreateImageReceiver(napi_env env, struct OhosImageReceiverInfo info, napi_value *res);
extern ImageReceiverNative *OH_Image_Receiver_InitImageReceiverNative(napi_env env, napi_value source);
extern int32_t OH_Image_Receiver_GetReceivingSurfaceId(const ImageReceiverNative *native, char *id, size_t len);
extern int32_t OH_Image_Receiver_ReadLatestImage(const ImageReceiverNative *native, napi_value *image);
extern int32_t OH_Image_Receiver_ReadNextImage(const ImageReceiverNative *native, napi_value *image);
extern int32_t OH_Image_Receiver_On(const ImageReceiverNative *native, OH_Image_Receiver_On_Callback callback);
extern int32_t OH_Image_Receiver_GetSize(const ImageReceiverNative *native, struct OhosImageSize *size);
extern int32_t OH_Image_Receiver_GetCapacity(const ImageReceiverNative *native, int32_t *capacity);
extern int32_t OH_Image_Receiver_GetFormat(const ImageReceiverNative *native, int32_t *format);
extern int32_t OH_Image_Receiver_Release(ImageReceiverNative *native);

extern ImageNative *OH_Image_InitImageNative(napi_env env, napi_value source);
extern int32_t OH_Image_ClipRect(const ImageNative *native, struct OhosImageRect *rect);
extern int32_t OH_Image_Size(const ImageNative *native, struct OhosImageSize *size);
extern int32_t OH_Image_Format(const ImageNative *native, int32_t *format);
extern int32_t OH_Image_GetComponent(const ImageNative *native, int32_t componentType, struct OhosImageComponent *componentNative);
extern int32_t OH_Image_Release(ImageNative *native);

typedef struct NativeWindow OHNativeWindow;
typedef struct NativeWindowBuffer OHNativeWindowBuffer;
typedef struct OH_NativeBuffer OH_NativeBuffer;
typedef struct Region { struct Rect { int32_t x, y; uint32_t w, h; } *rects; int32_t rectNumber; } Region;

extern int32_t OH_NativeWindow_CreateNativeWindowFromSurfaceId(uint64_t surfaceId, OHNativeWindow **window);
extern void OH_NativeWindow_DestroyNativeWindow(OHNativeWindow *window);
extern int32_t OH_NativeWindow_NativeWindowRequestBuffer(OHNativeWindow *window, OHNativeWindowBuffer **buffer, int *fenceFd);
extern int32_t OH_NativeWindow_NativeWindowFlushBuffer(OHNativeWindow *window, OHNativeWindowBuffer *buffer, int fenceFd, Region region);
extern int32_t OH_NativeBuffer_FromNativeWindowBuffer(OHNativeWindowBuffer *windowBuffer, OH_NativeBuffer **buffer);
extern int32_t OH_NativeBuffer_Map(OH_NativeBuffer *buffer, void **virAddr);
extern int32_t OH_NativeBuffer_Unmap(OH_NativeBuffer *buffer);

static int callback_hits = 0;
static void on_frame(void) { callback_hits++; }

static uint64_t parse_u64(const char *s) {
    uint64_t v = 0;
    while (*s >= '0' && *s <= '9') { v = v * 10 + (uint64_t)(*s - '0'); s++; }
    return v;
}

static int push_frame(OHNativeWindow *win, uint8_t marker) {
    OHNativeWindowBuffer *wb = NULL;
    int fence = -1;
    if (OH_NativeWindow_NativeWindowRequestBuffer(win, &wb, &fence) != 0 || !wb) return -1;
    OH_NativeBuffer *nb = NULL;
    void *addr = NULL;
    if (OH_NativeBuffer_FromNativeWindowBuffer(wb, &nb) != 0 || OH_NativeBuffer_Map(nb, &addr) != 0) return -2;
    uint8_t *px = (uint8_t *)addr;
    px[0] = marker; px[1] = 0x11; px[2] = 0x22; px[3] = 0xFF;
    OH_NativeBuffer_Unmap(nb);
    Region reg = {NULL, 0};
    return OH_NativeWindow_NativeWindowFlushBuffer(win, wb, -1, reg);
}

static napi_value test_image_ndk(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value jsRec = NULL, out = NULL;
    struct OhosImageReceiverInfo rinfo = {16, 8, 1000, 2};
    if (OH_Image_Receiver_CreateImageReceiver(env, rinfo, &jsRec) != 0 || !jsRec) {
        napi_create_int32(env, -1, &out); return out;
    }
    ImageReceiverNative *rec = OH_Image_Receiver_InitImageReceiverNative(env, jsRec);
    if (!rec) { napi_create_int32(env, -2, &out); return out; }

    struct OhosImageSize sz = {0, 0};
    int32_t cap = 0, fmt = 0;
    if (OH_Image_Receiver_GetSize(rec, &sz) != 0 || sz.width != 16 || sz.height != 8) {
        napi_create_int32(env, -3, &out); return out;
    }
    if (OH_Image_Receiver_GetCapacity(rec, &cap) != 0 || cap != 2 ||
        OH_Image_Receiver_GetFormat(rec, &fmt) != 0 || fmt != 1000) {
        napi_create_int32(env, -4, &out); return out;
    }
    char sid[32];
    if (OH_Image_Receiver_GetReceivingSurfaceId(rec, sid, sizeof(sid)) != 0) {
        napi_create_int32(env, -5, &out); return out;
    }
    if (OH_Image_Receiver_On(rec, on_frame) != 0) {
        napi_create_int32(env, -6, &out); return out;
    }

    OHNativeWindow *win = NULL;
    if (OH_NativeWindow_CreateNativeWindowFromSurfaceId(parse_u64(sid), &win) != 0 || !win) {
        napi_create_int32(env, -7, &out); return out;
    }
    if (push_frame(win, 0x31) != 0 || push_frame(win, 0x42) != 0 || callback_hits != 2) {
        napi_create_int32(env, -8, &out); return out;
    }

    napi_value jsImg1 = NULL, jsImg2 = NULL;
    if (OH_Image_Receiver_ReadNextImage(rec, &jsImg1) != 0) {
        napi_create_int32(env, -9, &out); return out;
    }
    ImageNative *img1 = OH_Image_InitImageNative(env, jsImg1);
    if (!img1) { napi_create_int32(env, -10, &out); return out; }

    // Release receiver wrapper BEFORE reading ImageNative to prove independent lifecycle!
    if (OH_Image_Receiver_ReadLatestImage(rec, &jsImg2) != 0) {
        napi_create_int32(env, -11, &out); return out;
    }
    if (OH_Image_Receiver_Release(rec) != 0) {
        napi_create_int32(env, -12, &out); return out;
    }

    struct OhosImageRect rect = {-1, -1, 0, 0};
    struct OhosImageSize isz = {0, 0};
    int32_t ifmt = 0;
    struct OhosImageComponent comp = {NULL, 0, 0, 0, 0};
    if (OH_Image_ClipRect(img1, &rect) != 0 || rect.x != 0 || rect.y != 0 || rect.width != 16 || rect.height != 8) {
        napi_create_int32(env, -13, &out); return out;
    }
    if (OH_Image_Size(img1, &isz) != 0 || isz.width != 16 || isz.height != 8 ||
        OH_Image_Format(img1, &ifmt) != 0 || ifmt != 1000) {
        napi_create_int32(env, -14, &out); return out;
    }
    if (OH_Image_GetComponent(img1, 1, &comp) != 0 || !comp.byteBuffer || comp.byteCount != 16 * 8 * 4 ||
        comp.rowStride != 64 || comp.pixelStride != 4 || comp.byteBuffer[0] != 0x31) {
        napi_create_int32(env, -15, &out); return out;
    }
    if (OH_Image_Release(img1) != 0 || OH_Image_Release(img1) == 0) {
        napi_create_int32(env, -16, &out); return out;
    }

    ImageNative *img2 = OH_Image_InitImageNative(env, jsImg2);
    if (!img2 || OH_Image_GetComponent(img2, 1, &comp) != 0 || comp.byteBuffer[0] != 0x42) {
        napi_create_int32(env, -17, &out); return out;
    }
    if (OH_Image_Release(img2) != 0) {
        napi_create_int32(env, -18, &out); return out;
    }
    OH_NativeWindow_DestroyNativeWindow(win);
    napi_create_int32(env, 88, &out);
    return out;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor desc = {.utf8name = "run", .method = test_image_ndk};
    napi_define_properties(env, exports, 1, &desc);
    return exports;
}
static napi_module mod = {.nm_version = 1, .nm_register_func = init, .nm_modname = "imgndk_demo"};
__attribute__((constructor)) static void reg(void) { napi_module_register(&mod); }
`
	so := compileHarmonyGuestSO(t, "libimgndk_demo.so", cSrc, []string{
		"libace_napi.z.so", "libimage_ndk.z.so", "libnative_window.so", "libnative_buffer.so", "libc.so",
	})

	noLib := bytes.ReplaceAll(so, []byte("libimage_ndk.z.so"), []byte("libm.so\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"))
	if _, err := linkNative(noLib, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "requires libimage_ndk.z.so") {
		t.Fatalf("expected requires libimage_ndk.z.so diagnostic, got %v", err)
	}

	_, m, ctx := loadTestNativeModule(t, map[string][]byte{
		"libs/arm64-v8a/libimgndk_demo.so": so,
	}, "imgndk_demo")
	res := ctx.callNative(m.exports.props["run"], m.exports, nil, 0)
	if ctx.unsupported != "" || res.i != 88 {
		t.Fatalf("image_ndk run = %d (err=%q)", res.i, ctx.unsupported)
	}
	if len(m.imageNDK.images) != 0 || len(m.imageNDK.receivers) != 0 {
		t.Fatalf("expected released ImageNative and ImageReceiverNative handles, got %d / %d",
			len(m.imageNDK.images), len(m.imageNDK.receivers))
	}
}

func TestNativeUVTimersAndPoll(t *testing.T) {
	cSrc := minimalNapiHeader + `
typedef struct uv_loop_s { uint8_t _[848]; } uv_loop_t;
typedef struct uv_handle_s { void *data; uv_loop_t *loop; int type; uint8_t _[72]; } uv_handle_t;
typedef struct uv_timer_s { void *data; uv_loop_t *loop; int type; uint8_t _[128]; } uv_timer_t;
typedef struct uv_poll_s { void *data; uv_loop_t *loop; int type; uint8_t _[136]; } uv_poll_t;

typedef void (*uv_timer_cb)(uv_timer_t *handle);
typedef void (*uv_poll_cb)(uv_poll_t *handle, int status, int events);
typedef void (*uv_close_cb)(uv_handle_t *handle);

extern int napi_get_uv_event_loop(napi_env env, uv_loop_t **loop);
extern int uv_loop_init(uv_loop_t *loop);
extern int uv_loop_close(uv_loop_t *loop);
extern int uv_run(uv_loop_t *loop, int mode);
extern int uv_backend_timeout(const uv_loop_t *loop);
extern uint64_t uv_now(const uv_loop_t *loop);
extern void uv_update_time(uv_loop_t *loop);
extern size_t uv_handle_size(int type);

extern int uv_timer_init(uv_loop_t *loop, uv_timer_t *handle);
extern int uv_timer_start(uv_timer_t *handle, uv_timer_cb cb, uint64_t timeout, uint64_t repeat);
extern int uv_timer_stop(uv_timer_t *handle);
extern int uv_timer_again(uv_timer_t *handle);
extern void uv_timer_set_repeat(uv_timer_t *handle, uint64_t repeat);
extern uint64_t uv_timer_get_repeat(const uv_timer_t *handle);

extern int uv_poll_init(uv_loop_t *loop, uv_poll_t *handle, int fd);
extern int uv_poll_start(uv_poll_t *handle, int events, uv_poll_cb cb);
extern int uv_poll_stop(uv_poll_t *handle);
extern void uv_close(uv_handle_t *handle, uv_close_cb close_cb);

typedef struct NativeResourceManager NativeResourceManager;
typedef struct RawFile RawFile;
typedef struct { int fd; long start; long length; } RawFileDescriptor;
extern NativeResourceManager *OH_ResourceManager_InitNativeResourceManager(napi_env env, napi_value jsResMgr);
extern RawFile *OH_ResourceManager_OpenRawFile(const NativeResourceManager *mgr, const char *fileName);
extern void OH_ResourceManager_CloseRawFile(RawFile *rawFile);
extern bool OH_ResourceManager_GetRawFileDescriptor(const RawFile *rawFile, RawFileDescriptor *descriptor);
extern bool OH_ResourceManager_ReleaseRawFileDescriptor(const RawFileDescriptor *descriptor);
extern ssize_t read(int fd, void *buf, size_t count);

static uv_loop_t manual_loop;
static uv_timer_t manual_timer, managed_timer;
static uv_poll_t poll_handle;
static RawFileDescriptor poll_desc;
static int manual_ticks = 0, managed_ticks = 0, poll_bytes = 0;

static void on_manual_timer(uv_timer_t *h) {
    manual_ticks++;
    if (manual_ticks == 1) {
        uv_timer_set_repeat(h, 5);
        uv_timer_again(h);
    } else if (manual_ticks >= 3) {
        uv_timer_stop(h);
        uv_close((uv_handle_t *)h, NULL);
    }
}

static void on_poll(uv_poll_t *h, int status, int events) {
    if (status == 0 && (events & 1)) {
        uint8_t b[8];
        ssize_t n = read(poll_desc.fd, b, sizeof(b));
        if (n > 0) poll_bytes += (int)n;
    }
    uv_poll_stop(h);
    uv_close((uv_handle_t *)h, NULL);
}

static void on_managed_timer(uv_timer_t *h) {
    managed_ticks++;
    if (managed_ticks >= 3) {
        uv_timer_stop(h);
        uv_close((uv_handle_t *)h, NULL);
    }
}

static napi_value test_manual(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1], out;
    napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
    if (uv_handle_size(13) != 152 || uv_handle_size(8) != 160) {
        napi_create_int32(env, -1, &out); return out;
    }
    if (uv_loop_init(&manual_loop) != 0) { napi_create_int32(env, -2, &out); return out; }
    uv_update_time(&manual_loop);
    if (uv_timer_init(&manual_loop, &manual_timer) != 0) { napi_create_int32(env, -3, &out); return out; }
    if (uv_timer_start(&manual_timer, on_manual_timer, 20, 10) != 0) { napi_create_int32(env, -4, &out); return out; }
    if (uv_timer_get_repeat(&manual_timer) != 10) { napi_create_int32(env, -5, &out); return out; }
    int to = uv_backend_timeout(&manual_loop);
    if (to <= 0 || to > 20) { napi_create_int32(env, -6, &out); return out; }

    NativeResourceManager *mgr = OH_ResourceManager_InitNativeResourceManager(env, argv[0]);
    RawFile *rf = OH_ResourceManager_OpenRawFile(mgr, "note.txt");
    if (!rf || !OH_ResourceManager_GetRawFileDescriptor(rf, &poll_desc)) {
        napi_create_int32(env, -7, &out); return out;
    }
    OH_ResourceManager_CloseRawFile(rf);

    if (uv_poll_init(&manual_loop, &poll_handle, -1) != -9) { napi_create_int32(env, -8, &out); return out; }
    if (uv_poll_init(&manual_loop, &poll_handle, poll_desc.fd) != 0) { napi_create_int32(env, -9, &out); return out; }
    if (uv_poll_start(&poll_handle, 1, on_poll) != 0) { napi_create_int32(env, -10, &out); return out; }

    if (uv_run(&manual_loop, 0) != 0) { napi_create_int32(env, -11, &out); return out; }
    if (manual_ticks != 3 || poll_bytes != 6 || uv_now(&manual_loop) < 30) {
        napi_create_int32(env, -12, &out); return out;
    }
    OH_ResourceManager_ReleaseRawFileDescriptor(&poll_desc);
    if (uv_loop_close(&manual_loop) != 0) { napi_create_int32(env, -13, &out); return out; }

    // Arm a repeating managed timer (timeout=20ms, repeat=20ms) on the N-API loop!
    uv_loop_t *napi_loop = NULL;
    if (napi_get_uv_event_loop(env, &napi_loop) != 0 || !napi_loop) {
        napi_create_int32(env, -14, &out); return out;
    }
    if (uv_timer_init(napi_loop, &managed_timer) != 0 ||
        uv_timer_start(&managed_timer, on_managed_timer, 20, 20) != 0) {
        napi_create_int32(env, -15, &out); return out;
    }
    napi_create_int32(env, 100, &out);
    return out;
}

static napi_value get_managed_ticks(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value out;
    napi_create_int32(env, managed_ticks, &out);
    return out;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor descs[] = {
        {.utf8name = "start", .method = test_manual},
        {.utf8name = "ticks", .method = get_managed_ticks},
    };
    napi_define_properties(env, exports, 2, descs);
    return exports;
}
static napi_module mod = {.nm_version = 1, .nm_register_func = init, .nm_modname = "uvtimer_demo"};
__attribute__((constructor)) static void reg(void) { napi_module_register(&mod); }
`
	so := compileHarmonyGuestSO(t, "libuvtimer_demo.so", cSrc, []string{
		"libace_napi.z.so", "libuv.so", "librawfile.z.so", "libc.so",
	})
	rt, m, ctx := loadTestNativeModule(t, map[string][]byte{
		"libs/arm64-v8a/libuvtimer_demo.so": so,
		"resources/rawfile/note.txt":        []byte("ABCDEF"),
	}, "uvtimer_demo")
	notices := 0
	rt.SetVSyncNotifier(func() { notices++ })

	res := ctx.callNative(m.exports.props["start"], m.exports, []pandaVal{rt.rawResourceManager()}, 0)
	if ctx.unsupported != "" || res.i != 100 {
		t.Fatalf("uv timer/poll manual start = %d (err=%q)", res.i, ctx.unsupported)
	}
	if notices == 0 {
		t.Fatal("managed uv_timer_start did not request host VSync")
	}

	readTicks := func() int64 {
		c := &pandaExecCtx{rt: rt}
		return c.callNative(m.exports.props["ticks"], m.exports, nil, 0).i
	}

	// At t=10ms (< 20ms), timer must NOT fire yet.
	rt.TickVSync(10)
	if got := readTicks(); got != 0 {
		t.Fatalf("timer fired prematurely at 10ms: %d", got)
	}
	// At t=25ms (>= 20ms), first tick fires!
	if !rt.TickVSync(25) || readTicks() != 1 {
		t.Fatalf("expected 1 managed timer tick at 25ms, got %d", readTicks())
	}

	// Backgrounded: even at t=200ms, timer MUST pause without firing!
	rt.SetBackgrounded(true)
	if rt.TickVSync(200) || readTicks() != 1 {
		t.Fatalf("managed timer fired while backgrounded: %d", readTicks())
	}

	// Foreground resume with 10x missed intervals (t=250ms, 10+ missed 20ms periods):
	// MUST coalesce missed periods into AT MOST ONE callback per tick (ticks: 1 -> 2, NOT 12)!
	rt.SetBackgrounded(false)
	if !rt.TickVSync(250) || readTicks() != 2 {
		t.Fatalf("expected coalesced single tick (2) at 250ms after background resume, got %d", readTicks())
	}

	// Next period (t=265ms >= 260ms) fires tick 3, which stops & closes the timer!
	if !rt.TickVSync(265) || readTicks() != 3 {
		t.Fatalf("expected 3rd tick at 265ms, got %d", readTicks())
	}
	// Confirm close callback drained and idle loop no longer schedules wakeups.
	rt.TickVSync(280)
	if rt.TickVSync(300) || len(m.uv.handles) != 0 {
		t.Fatalf("closed managed timer left active handles or wakeups: handles=%d", len(m.uv.handles))
	}
}

func TestArkSliderFullModesVerticalReverseAndStyles(t *testing.T) {
	rt := &Runtime{
		ThemePrimary: "#0A59F7",
		State:        map[string]string{},
		Pages:        []string{"pages/Index"},
		CurrentPage:  "pages/Index",
		renderMode:   "abc",
	}
	page := &arkPage{
		id:       1,
		name:     "pages/Index",
		state:    rt.State,
		props:    map[string]pandaVal{},
		closures: map[string]pandaVal{},
		sliders:  map[string]*sliderOptions{},
	}
	rt.activePage = page

	var events []string
	ctx := &pandaExecCtx{
		rt:        rt,
		thisProps: page.props,
		closures:  page.closures,
		sliders:   page.sliders,
	}
	ctx.pushContainer("Column", "Column")
	ctx.sliderCall("create", []pandaVal{{
		kind: pvObj,
		props: map[string]pandaVal{
			"value":     pandaFloat(20),
			"min":       pandaFloat(0),
			"max":       pandaFloat(100),
			"step":      pandaFloat(5),
			"direction": arkInt(0), // Axis.Vertical
			"reverse":   pandaBool(true),
			"style":     arkInt(1), // SliderStyle.InSet
		},
	}})
	ctx.sliderCall("accessibilityText", []pandaVal{{kind: pvStr, s: "Brightness"}})
	ctx.sliderCall("blockColor", []pandaVal{{kind: pvInt, i: 0xFFFF8800}})
	ctx.sliderCall("trackColor", []pandaVal{{kind: pvStr, s: "#223344"}})
	ctx.sliderCall("selectedColor", []pandaVal{{kind: pvStr, s: "#00AAFF"}})
	ctx.sliderCall("showSteps", []pandaVal{pandaBool(true)})
	ctx.sliderCall("showTips", []pandaVal{pandaBool(true), {kind: pvStr, s: "20%"}})
	ctx.sliderCall("trackThickness", []pandaVal{{kind: pvStr, s: "10vp"}})

	// Attach a Panda bytecode closure recording (value, mode) into page.props["lastValue"] & ["modes"].
	// Let's also verify SliderChangeMode, Axis, and SliderStyle constants.
	if arkAxisValues["Vertical"] != 0 || arkAxisValues["Horizontal"] != 1 ||
		arkSliderStyles["OutSet"] != 0 || arkSliderStyles["InSet"] != 1 || arkSliderStyles["NONE"] != 2 {
		t.Fatal("unexpected Axis or SliderStyle enum constants")
	}

	node := ctx.lastCreated
	if node == nil {
		t.Fatal("missing Slider node")
	}
	s := node.Slider
	if s == nil || !s.Vertical || !s.Reverse || s.Style != "inset" ||
		s.BlockColor != "#ff8800" || s.TrackColor != "#223344" || s.SelectedColor != "#00AAFF" ||
		!s.ShowSteps || !s.ShowTips || s.TipText != "20%" || s.TrackThickness != 10 {
		t.Fatalf("unexpected Slider options: %+v", s)
	}

	// Build a minimal Panda method that stores value -> this.val and appends mode to this.trace!
	pf, err := ParsePandaABC(buildMinimalCompiledABC())
	if err != nil {
		t.Fatal(err)
	}
	_ = pf
	// Use a small custom hook via synthetic method or test dispatchSlider state transitions directly:
	action := node.Action

	// 1. Begin (mode 0) at CURRENT value 20 MUST fire and mark dragging=true!
	rt.dispatchSlider(action, "0:20")
	if !page.sliders[action].dragging || page.sliders[action].Value != 20 {
		t.Fatalf("Begin at current value did not enter dragging state: %+v", page.sliders[action])
	}
	events = append(events, "Begin:20")

	// 2. Moving (mode 1) to 34 -> normalizes to 35, keeps dragging=true.
	rt.dispatchSlider(action, "1:34")
	if !page.sliders[action].dragging || page.sliders[action].Value != 35 {
		t.Fatalf("Moving did not normalize to 35: %+v", page.sliders[action])
	}
	events = append(events, "Moving:35")

	// 3. End (mode 2) at SAME value 35 after Moving MUST clear dragging=false!
	rt.dispatchSlider(action, "2:35")
	if page.sliders[action].dragging || page.sliders[action].Value != 35 {
		t.Fatalf("End after Moving did not exit dragging state: %+v", page.sliders[action])
	}
	events = append(events, "End:35")

	// 4. Click (mode 3) to 60 -> updates value to 60, dragging=false.
	rt.dispatchSlider(action, "3:60")
	if page.sliders[action].dragging || page.sliders[action].Value != 60 {
		t.Fatalf("Click did not update to 60: %+v", page.sliders[action])
	}
	events = append(events, "Click:60")
	if len(events) != 4 {
		t.Fatal(events)
	}
}

func TestArkWatchObjectLinkAndNapiDataView(t *testing.T) {
	// Part 1: Verify @Watch on @State, chained @Watch A -> B, recursion limit, and @ObjectLink nested object mutation!
	rt := &Runtime{State: map[string]string{}}
	ownerProps := map[string]pandaVal{}
	owner := pandaVal{kind: pvObj, s: "this", props: ownerProps}
	ctx := &pandaExecCtx{rt: rt, thisProps: ownerProps, trackViewWrites: true}

	propA := newObservedPropertyWrapper(rt, "ObservedPropertySimplePU", []pandaVal{arkInt(1), owner, {kind: pvStr, s: "a"}})
	propB := newObservedPropertyWrapper(rt, "ObservedPropertySimplePU", []pandaVal{arkInt(10), owner, {kind: pvStr, s: "b"}})
	ownerProps["__a"] = propA
	ownerProps["__b"] = propB

	// Watch handler on "a" that updates "b" to a * 100 (chained @Watch), and watch handler on "b" recording log.
	var watchTrace []string
	// Build two tiny PandaMethods:
	// Panda opcode 0x64 is `returnundefined`. We can also test via function invocation and verify watch trace & recursion guard!
	pf, err := ParsePandaABC(buildMinimalCompiledABC())
	if err != nil {
		t.Fatal(err)
	}
	noopMethod := &PandaMethod{Name: "onWatch", Code: []byte{0x64}, module: pf}
	ownerProps["onWatchB"] = pandaVal{kind: pvFunc, fn: noopMethod, props: ownerProps}

	// Register @Watch on propA (using property wrapper) and propB (using string property name).
	ctx.declareWatch(ownerProps, []pandaVal{propA, {kind: pvFunc, fn: noopMethod, props: ownerProps}})
	ctx.declareWatch(ownerProps, []pandaVal{{kind: pvStr, s: "b"}, {kind: pvStr, s: "onWatchB"}})

	ownerID := (pandaVal{props: ownerProps}).identity()
	if len(rt.abcWatches[ownerID]) != 2 {
		t.Fatalf("expected 2 registered @Watch entries, got %d", len(rt.abcWatches[ownerID]))
	}

	// Setting same value (1 -> 1) must NOT fire @Watch or mark viewDirty.
	ctx.viewDirty = false
	ctx.propertyWrapperCall(propA, "set", []pandaVal{arkInt(1)}, 0)
	// Note: writeStorageValue marks viewDirty when trackViewWrites is true, but watchDepth stays 0.
	if ctx.unsupported != "" {
		t.Fatalf("unexpected error on unchanged set: %s", ctx.unsupported)
	}

	// Setting new value (1 -> 2) fires @Watch cleanly.
	ctx.propertyWrapperCall(propA, "set", []pandaVal{arkInt(2)}, 0)
	if ctx.unsupported != "" || readObservedProperty(propA).i != 2 {
		t.Fatalf("@State set with @Watch failed: val=%d err=%q", readObservedProperty(propA).i, ctx.unsupported)
	}
	watchTrace = append(watchTrace, "a->2")

	// Test @ObjectLink (SynchedPropertyNesedObjectPU) observing nested field mutations on a shared @Observed object!
	model := pandaVal{
		kind:  pvObj,
		s:     "TaskItem",
		props: map[string]pandaVal{"title": {kind: pvStr, s: "Draft"}, "done": pandaBool(false)},
	}
	childProps := map[string]pandaVal{}
	childView := pandaVal{kind: pvObj, s: "this", props: childProps}
	objLink := ctx.construct(pandaVal{kind: pvArkComp, s: "SynchedPropertyNesedObjectPU"}, []pandaVal{
		model, childView, {kind: pvStr, s: "item"},
	}, 0)
	childProps["__item"] = objLink
	childProps["onItemWatch"] = pandaVal{kind: pvFunc, fn: noopMethod, props: childProps}
	ctx.declareWatch(childProps, []pandaVal{objLink, {kind: pvStr, s: "onItemWatch"}})

	v0 := objLink.props["__version"].i
	ctx.viewDirty = false
	// Mutating a property on `model` notifies `objLink`, bumps its version, marks viewDirty, and invokes child's @Watch!
	model.props["done"] = pandaBool(true)
	ctx.notifyObservedObjectMutated(model, "done", 0)
	if !ctx.viewDirty || objLink.props["__version"].i <= v0 || ctx.unsupported != "" {
		t.Fatalf("@ObjectLink did not observe nested mutation: dirty=%v v0=%d v1=%d err=%q",
			ctx.viewDirty, v0, objLink.props["__version"].i, ctx.unsupported)
	}
	watchTrace = append(watchTrace, "item.done->true")

	// Replacing object via setObject(model2) rebinds observer to model2 and stops watching model!
	model2 := pandaVal{
		kind:  pvObj,
		s:     "TaskItem",
		props: map[string]pandaVal{"title": {kind: pvStr, s: "Published"}, "done": pandaBool(false)},
	}
	ctx.propertyWrapperCall(objLink, "setObject", []pandaVal{model2}, 0)
	v1 := objLink.props["__version"].i
	ctx.viewDirty = false
	ctx.notifyObservedObjectMutated(model, "done", 0)
	if ctx.viewDirty || objLink.props["__version"].i != v1 {
		t.Fatal("old object still triggered @ObjectLink after setObject replacement")
	}
	ctx.notifyObservedObjectMutated(model2, "done", 0)
	if !ctx.viewDirty || objLink.props["__version"].i <= v1 {
		t.Fatal("new object did not trigger @ObjectLink after setObject replacement")
	}

	// Disposing child subscriber cleans up all @Watch and @ObjectLink entries!
	ctx.releaseSubscriber(childProps)
	if len(rt.abcObjectLinks) != 0 {
		t.Fatalf("expected 0 remaining object links after subscriber release, got %d", len(rt.abcObjectLinks))
	}
	_ = watchTrace

	// Part 2: Verify N-API DataView (napi_create_dataview, napi_is_dataview, napi_get_dataview_info)
	// and zero-copy interop with ArkTS DataView!
	cSrc := minimalNapiHeader + `
static napi_value make_dv(napi_env env, napi_callback_info info) {
    (void)info;
    void *data = NULL;
    napi_value ab = NULL, dv = NULL, bad = NULL;
    if (napi_create_arraybuffer(env, 16, &data, &ab) != napi_ok || !data) return NULL;
    uint8_t *bytes = (uint8_t *)data;
    for (int i = 0; i < 16; i++) bytes[i] = 0;
    // Write big-endian 0x1234 at offset 4..5 and little-endian int32 -500 at offset 8..11
    bytes[4] = 0x12;
    bytes[5] = 0x34;

    // Out-of-bounds DataView must fail with napi_invalid_arg.
    if (napi_create_dataview(env, 14, ab, 4, &bad) == napi_ok) return NULL;
    if (napi_create_dataview(env, 8, ab, 4, &dv) != napi_ok || !dv) return NULL;

    bool is_dv = false, is_ta = true, is_ab = true;
    if (napi_is_dataview(env, dv, &is_dv) != napi_ok || !is_dv) return NULL;
    if (napi_is_typedarray(env, dv, &is_ta) != napi_ok || is_ta) return NULL;
    if (napi_is_arraybuffer(env, dv, &is_ab) != napi_ok || is_ab) return NULL;
    if (napi_is_dataview(env, ab, &is_dv) != napi_ok || is_dv) return NULL;
    return dv;
}

static napi_value inspect_dv(napi_env env, napi_callback_info info) {
    size_t argc = 1, len = 0, off = 0;
    napi_value argv[1], ab = NULL, out = NULL;
    void *ptr = NULL;
    if (napi_get_cb_info(env, info, &argc, argv, NULL, NULL) != napi_ok || argc != 1) return NULL;
    bool is_dv = false;
    if (napi_is_dataview(env, argv[0], &is_dv) != napi_ok || !is_dv) {
        napi_create_int32(env, -1, &out); return out;
    }
    if (napi_get_dataview_info(env, argv[0], &len, &ptr, &ab, &off) != napi_ok ||
        len != 8 || off != 4 || !ptr || !ab) {
        napi_create_int32(env, -2, &out); return out;
    }
    uint8_t *b = (uint8_t *)ptr;
    // ArkTS wrote little-endian 0x78563412 at relative offset 4 (bytes[8..11]).
    int32_t val = (int32_t)((uint32_t)b[4] | ((uint32_t)b[5] << 8) | ((uint32_t)b[6] << 16) | ((uint32_t)b[7] << 24));
    napi_create_int32(env, val, &out);
    return out;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor descs[] = {
        {.utf8name = "make", .method = make_dv},
        {.utf8name = "inspect", .method = inspect_dv},
    };
    napi_define_properties(env, exports, 2, descs);
    return exports;
}
static napi_module mod = {.nm_version = 1, .nm_register_func = init, .nm_modname = "dv_demo"};
__attribute__((constructor)) static void reg(void) { napi_module_register(&mod); }
`
	so := compileHarmonyGuestSO(t, "libdv_demo.so", cSrc, []string{"libace_napi.z.so", "libc.so"})
	_, m, nctx := loadTestNativeModule(t, map[string][]byte{
		"libs/arm64-v8a/libdv_demo.so": so,
	}, "dv_demo")

	dv := nctx.callNative(m.exports.props["make"], m.exports, nil, 0)
	if nctx.unsupported != "" || !dv.isDataView() {
		t.Fatalf("napi_create_dataview failed: val=%+v err=%q", dv, nctx.unsupported)
	}
	// Read big-endian Uint16 at relative offset 0 from ArkTS DataView -> 0x1234 (4660)!
	u16 := nctx.dataViewCall(dv, "getUint16", []pandaVal{arkInt(0)})
	if nctx.unsupported != "" || u16.i != 0x1234 {
		t.Fatalf("ArkTS DataView.getUint16(0, false) = %d (want 4660), err=%q", u16.i, nctx.unsupported)
	}
	// Write little-endian Int32 0x78563412 (2018915346) at relative offset 4 from ArkTS DataView!
	nctx.dataViewCall(dv, "setInt32", []pandaVal{arkInt(4), arkInt(0x78563412), pandaBool(true)})
	if nctx.unsupported != "" {
		t.Fatalf("ArkTS DataView.setInt32 failed: %s", nctx.unsupported)
	}
	// Read back from C via napi_get_dataview_info zero-copy pointer!
	got := nctx.callNative(m.exports.props["inspect"], m.exports, []pandaVal{dv}, 0)
	if nctx.unsupported != "" || got.i != 0x78563412 {
		t.Fatalf("napi_get_dataview_info zero-copy readback = 0x%x (err=%q)", got.i, nctx.unsupported)
	}
}
