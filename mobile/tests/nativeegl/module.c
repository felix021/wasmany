#include <EGL/egl.h>
#include <GLES3/gl3.h>
#include <ace/xcomponent/native_interface_xcomponent.h>
#include <napi/native_api.h>

#define REQUIRE(expr) do { if (!(expr)) { failed = __LINE__; return; } } while (0)
#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static EGLDisplay display;
static EGLContext context;
static EGLSurface screen, offscreen;
static unsigned failed, frames, destroyed;
static void (*set_scissor)(GLint, GLint, GLsizei, GLsizei);

static int pixel(const GLubyte value[4], int r, int g, int b, int a) {
    return value[0] == r && value[1] == g && value[2] == b && value[3] == a;
}

static void paint(unsigned frame) {
    REQUIRE(eglMakeCurrent(display, screen, screen, context));
    EGLint w, h;
    REQUIRE(eglQuerySurface(display, screen, EGL_WIDTH, &w) && eglQuerySurface(display, screen, EGL_HEIGHT, &h));
    REQUIRE((w == 96 || w == 120) && h == 64);
    glViewport(0, 0, 1, 1);
    glDisable(GL_SCISSOR_TEST);
    if (frame > 1) glClearColor(42/255.f, 179/255.f, 94/255.f, 1.f);
    else glClearColor(32/255.f, 93/255.f, 166/255.f, 1.f);
    glClear(GL_COLOR_BUFFER_BIT | GL_DEPTH_BUFFER_BIT);
    glEnable(GL_SCISSOR_TEST);
    set_scissor(4, 10, 12, 8);
    glClearColor(218/255.f, 140/255.f, 55/255.f, 1.f);
    glClear(GL_COLOR_BUFFER_BIT);
    GLubyte value[4];
    glReadPixels(5, 11, 1, 1, GL_RGBA, GL_UNSIGNED_BYTE, value);
    REQUIRE(pixel(value, 218, 140, 55, 255));
    glReadPixels(5, 9, 1, 1, GL_RGBA, GL_UNSIGNED_BYTE, value);
    REQUIRE(frame > 1 ? pixel(value, 42, 179, 94, 255) : pixel(value, 32, 93, 166, 255));
    REQUIRE(glGetError() == GL_NO_ERROR);
    REQUIRE(eglMakeCurrent(display, screen, offscreen, context));
    glReadPixels(0, 1, 1, 1, GL_RGBA, GL_UNSIGNED_BYTE, value);
    REQUIRE(pixel(value, 200, 90, 10, 255) && glGetError() == GL_NO_ERROR);
    REQUIRE(eglSwapBuffers(display, screen) && eglGetError() == EGL_SUCCESS);
    frames++;
}

static void created(OH_NativeXComponent *component, void *window) {
    uint64_t width, height;
    REQUIRE(OH_NativeXComponent_GetXComponentSize(component, window, &width, &height) == 0 && width == 96 && height == 64);
    REQUIRE(eglGetDisplay((EGLNativeDisplayType)1) == EGL_NO_DISPLAY && eglGetError() == EGL_BAD_PARAMETER);
    display = eglGetDisplay(EGL_DEFAULT_DISPLAY);
    EGLint major, minor, count;
    EGLConfig config;
    REQUIRE(display != EGL_NO_DISPLAY && !eglGetConfigs(display, &config, 1, &count));
    REQUIRE(eglGetError() == EGL_NOT_INITIALIZED && eglGetError() == EGL_SUCCESS);
    REQUIRE(eglInitialize(display, &major, &minor) && major == 1 && minor == 5);
    REQUIRE(eglBindAPI(EGL_OPENGL_ES_API) && eglQueryAPI() == EGL_OPENGL_ES_API);
    REQUIRE(eglQueryString(display, EGL_VENDOR) && eglQueryString(display, EGL_CLIENT_APIS));
    const EGLint filter[] = {EGL_SURFACE_TYPE, EGL_WINDOW_BIT|EGL_PBUFFER_BIT, EGL_RENDERABLE_TYPE,
        EGL_OPENGL_ES3_BIT, EGL_RED_SIZE, 8, EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8, EGL_ALPHA_SIZE, 8, EGL_NONE};
    const EGLint depth[] = {EGL_DEPTH_SIZE, 24, EGL_NONE};
    REQUIRE(eglChooseConfig(display, depth, &config, 1, &count) && count == 0);
    REQUIRE(eglChooseConfig(display, filter, NULL, 0, &count) && count == 1);
    REQUIRE(eglChooseConfig(display, filter, &config, 1, &count) && count == 1);
    EGLint size;
    REQUIRE(eglGetConfigAttrib(display, config, EGL_ALPHA_SIZE, &size) && size == 8);
    const EGLint version[] = {EGL_CONTEXT_CLIENT_VERSION, 3, EGL_NONE};
    context = eglCreateContext(display, config, EGL_NO_CONTEXT, version);
    REQUIRE(context != EGL_NO_CONTEXT && eglGetCurrentContext() == EGL_NO_CONTEXT);
    screen = eglCreateWindowSurface(display, config, (EGLNativeWindowType)window, NULL);
    REQUIRE(screen != EGL_NO_SURFACE);
    REQUIRE(eglCreateWindowSurface(display, config, (EGLNativeWindowType)window, NULL) == EGL_NO_SURFACE);
    REQUIRE(eglGetError() == EGL_BAD_ALLOC);
    const EGLint dimensions[] = {EGL_WIDTH, 7, EGL_HEIGHT, 5, EGL_NONE};
    offscreen = eglCreatePbufferSurface(display, config, dimensions);
    REQUIRE(offscreen != EGL_NO_SURFACE && eglMakeCurrent(display, offscreen, offscreen, context));
    REQUIRE(eglGetCurrentDisplay() == display && eglGetCurrentSurface(EGL_READ) == offscreen &&
        eglGetCurrentContext() == context && glGetString(GL_VERSION));
    set_scissor = (void (*)(GLint, GLint, GLsizei, GLsizei))eglGetProcAddress("glScissor");
    REQUIRE(set_scissor && !eglGetProcAddress("glDrawArrays"));
    glClearColor(200/255.f, 90/255.f, 10/255.f, 1.f);
    glClear(GL_COLOR_BUFFER_BIT);
    glPixelStorei(GL_PACK_ALIGNMENT, 8);
    GLubyte rows[28];
    for (unsigned i = 0; i < sizeof(rows); i++) rows[i] = 0xa5;
    glReadPixels(0, 0, 3, 2, GL_RGBA, GL_UNSIGNED_BYTE, rows);
    REQUIRE(pixel(rows, 200, 90, 10, 255) && pixel(rows+16, 200, 90, 10, 255));
    REQUIRE(rows[12] == 0xa5 && rows[15] == 0xa5);
    glPixelStorei(GL_PACK_ALIGNMENT, 4);
    glEnable(0x123456);
    REQUIRE(glGetError() == GL_INVALID_ENUM && glGetError() == GL_NO_ERROR);
    REQUIRE(eglSwapBuffers(display, offscreen));
    paint(1);
}

static void changed(OH_NativeXComponent *component, void *window) {
    (void)component;
    (void)window;
    paint(2);
}

static void closed(OH_NativeXComponent *component, void *window) {
    (void)component;
    (void)window;
    REQUIRE(eglDestroySurface(display, screen) && eglDestroyContext(display, context));
    REQUIRE(eglGetCurrentSurface(EGL_DRAW) == screen && eglGetCurrentContext() == context);
    REQUIRE(eglMakeCurrent(display, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT));
    REQUIRE(!eglQuerySurface(display, screen, EGL_WIDTH, &(EGLint){0}) && eglGetError() == EGL_BAD_SURFACE);
    REQUIRE(eglDestroySurface(display, offscreen) && eglTerminate(display) && eglReleaseThread());
    REQUIRE(eglGetCurrentDisplay() == EGL_NO_DISPLAY);
    destroyed++;
}

static napi_value state(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value value;
    if (failed) {
        const char text[] = {'E', 'G', 'L', ' ',
            (char)('0' + failed / 100), (char)('0' + failed / 10 % 10), (char)('0' + failed % 10), 0};
        napi_throw_error(env, NULL, text);
        return NULL;
    }
    CHECK(napi_create_uint32(env, frames * 10 + destroyed, &value) == napi_ok);
    return value;
}

static napi_value redraw(napi_env env, napi_callback_info info) {
    paint(2);
    return state(env, info);
}

static OH_NativeXComponent_Callback callbacks = {created, changed, closed, NULL};

static napi_value init(napi_env env, napi_value exports) {
    napi_value object;
    bool found;
    CHECK(napi_has_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &found) == napi_ok);
    if (found) {
        OH_NativeXComponent *component;
        CHECK(napi_get_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &object) == napi_ok);
        CHECK(napi_unwrap(env, object, (void **)&component) == napi_ok && component);
        CHECK(OH_NativeXComponent_RegisterCallback(component, &callbacks) == 0);
    }
    napi_property_descriptor methods[] = {
        {.utf8name = "state", .method = state},
        {.utf8name = "redraw", .method = redraw},
    };
    CHECK(napi_define_properties(env, exports, 2, methods) == napi_ok);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "egl_demo"};
__attribute__((constructor)) static void register_demo(void) { napi_module_register(&module); }
