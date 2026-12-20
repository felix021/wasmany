#include <node_api.h>

#ifdef USE_DRAWING_SDK
#include <native_drawing/drawing_bitmap.h>
#include <native_drawing/drawing_brush.h>
#include <native_drawing/drawing_canvas.h>
#include <native_drawing/drawing_color.h>
#include <native_drawing/drawing_rect.h>
#else
#include "drawing_abi.h"
#endif

extern void *memcpy(void *, const void *, size_t);

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)
enum { width = 96, height = 72 };
static const OH_Drawing_BitmapFormat rgba = {COLOR_FORMAT_RGBA_8888, ALPHA_FORMAT_OPAQUE};
static const OH_Drawing_BitmapFormat premul = {COLOR_FORMAT_BGRA_8888, ALPHA_FORMAT_PREMUL};

// A single uncompressed DEFLATE block is sufficient for this image.
static void put32(uint8_t **out, uint32_t value) {
    for (int shift = 24; shift >= 0; shift -= 8) {
        *(*out)++ = (uint8_t)(value >> shift);
    }
}

static void chunk(uint8_t **out, const char *tag, const uint8_t *data, size_t size) {
    uint32_t crc = ~0u;
    put32(out, (uint32_t)size);
    uint8_t *start = *out;
    memcpy(start, tag, 4);
    if (size > 0) {
        memcpy(start + 4, data, size);
    }
    *out += size + 4;
    for (uint8_t *p = start; p != *out; ++p) {
        crc ^= *p;
        for (int bit = 0; bit < 8; ++bit) {
            crc = (crc >> 1) ^ ((0u - (crc & 1)) & 0xedb88320u);
        }
    }
    put32(out, ~crc);
}

static napi_value image_uri(napi_env env, const uint8_t *rgba_pixels) {
    enum { raw_size = (width * 4 + 1) * height, png_size = raw_size + 68 };
    uint8_t deflate[raw_size + 11] = {
        0x78, 1, 1, (uint8_t)raw_size, raw_size >> 8,
        (uint8_t)~raw_size, (uint8_t)(~raw_size >> 8)
    };
    uint8_t *p = deflate + 7;
    for (int y = 0; y < height; ++y) {
        *p++ = 0;
        memcpy(p, rgba_pixels + y * width * 4, width * 4);
        p += width * 4;
    }
    uint32_t a = 1, b = 0;
    for (const uint8_t *q = deflate + 7; q < p; ++q) {
        a = (a + *q) % 65521;
        b = (b + a) % 65521;
    }
    put32(&p, b << 16 | a);

    uint8_t png[png_size] = {137, 'P', 'N', 'G', 13, 10, 26, 10};
    const uint8_t ihdr[] = {0, 0, 0, width, 0, 0, 0, height, 8, 6, 0, 0, 0};
    p = png + 8;
    chunk(&p, "IHDR", ihdr, sizeof(ihdr));
    chunk(&p, "IDAT", deflate, sizeof(deflate));
    chunk(&p, "IEND", NULL, 0);
    CHECK(p == png + sizeof(png));

    static const char alphabet[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    char uri[22 + 4 * ((png_size + 2) / 3)] = "data:image/png;base64,";
    size_t out = 22;
    for (size_t i = 0; i < sizeof(png); i += 3) {
        uint32_t v = (uint32_t)png[i] << 16;
        if (i + 1 < sizeof(png)) v |= (uint32_t)png[i + 1] << 8;
        if (i + 2 < sizeof(png)) v |= png[i + 2];
        uri[out++] = alphabet[(v >> 18) & 63];
        uri[out++] = alphabet[(v >> 12) & 63];
        uri[out++] = i + 1 < sizeof(png) ? alphabet[(v >> 6) & 63] : '=';
        uri[out++] = i + 2 < sizeof(png) ? alphabet[v & 63] : '=';
    }
    napi_value value;
    CHECK(napi_create_string_utf8(env, uri, out, &value) == napi_ok);
    return value;
}

static napi_value render(napi_env env, napi_callback_info info) {
    (void)info;
    OH_Drawing_Bitmap *bitmap = OH_Drawing_BitmapCreate();
    OH_Drawing_Canvas *canvas = OH_Drawing_CanvasCreate();
    OH_Drawing_Brush *brush = OH_Drawing_BrushCreate();
    OH_Drawing_BitmapBuild(bitmap, width, height, &rgba);
    CHECK(OH_Drawing_BitmapGetWidth(bitmap) == width && OH_Drawing_BitmapGetHeight(bitmap) == height);
    OH_Drawing_CanvasBind(canvas, bitmap);
    OH_Drawing_CanvasClear(canvas, 0xff163355);

    uint32_t orange = OH_Drawing_ColorSetArgb(255, 240, 128, 32);
    OH_Drawing_BrushSetColor(brush, orange);
    OH_Drawing_BrushSetAntiAlias(brush, true);
    CHECK(OH_Drawing_BrushGetColor(brush) == orange && OH_Drawing_BrushIsAntiAlias(brush));
    OH_Drawing_CanvasAttachBrush(canvas, brush);
    OH_Drawing_BrushSetColor(brush, 0x8020e0a0);
    OH_Drawing_Rect *r = OH_Drawing_RectCreate(13.5f, 12.5f, 70.5f, 52.5f);
    OH_Drawing_CanvasDrawRect(canvas, r);
    OH_Drawing_RectDestroy(r);

    OH_Drawing_CanvasAttachBrush(canvas, brush);
    OH_Drawing_BrushDestroy(brush);
    r = OH_Drawing_RectCreate(54.0f, 36.0f, 108.0f, 64.0f);
    OH_Drawing_CanvasDrawRect(canvas, r);
    OH_Drawing_RectDestroy(r);
    OH_Drawing_CanvasDetachBrush(canvas);

    uint8_t *pixels = OH_Drawing_BitmapGetPixels(bitmap);
    CHECK(pixels != NULL);
    napi_value uri = image_uri(env, pixels);
    OH_Drawing_CanvasDestroy(canvas);
    OH_Drawing_BitmapDestroy(bitmap);
    return uri;
}

static OH_Drawing_Bitmap *persistent;
static OH_Drawing_Canvas *persistent_canvas;
static OH_Drawing_Bitmap *large[4];
static uint8_t *prior_pixels;

static napi_value store(napi_env env, napi_callback_info info) {
    size_t count = 1;
    napi_value arg;
    uint32_t red;
    CHECK(napi_get_cb_info(env, info, &count, &arg, NULL, NULL) == napi_ok);
    CHECK(napi_get_value_uint32(env, arg, &red) == napi_ok);
    persistent = OH_Drawing_BitmapCreate();
    persistent_canvas = OH_Drawing_CanvasCreate();
    OH_Drawing_BitmapBuild(persistent, 1, 1, &premul);
    OH_Drawing_CanvasBind(persistent_canvas, persistent);
    OH_Drawing_CanvasClear(persistent_canvas, OH_Drawing_ColorSetArgb(128, (uint8_t)red, 24, 200));
    prior_pixels = OH_Drawing_BitmapGetPixels(persistent);
    CHECK(prior_pixels != NULL);
    napi_value result;
    CHECK(napi_create_int64(env, (intptr_t)prior_pixels, &result) == napi_ok);
    return result;
}

static napi_value read_pixel(napi_env env, napi_callback_info info) {
    (void)info;
    uint8_t *pixel = OH_Drawing_BitmapGetPixels(persistent);
    CHECK(pixel != NULL && pixel == prior_pixels);
    napi_value result;
    CHECK(napi_create_uint32(env, (uint32_t)pixel[3] << 24 | (uint32_t)pixel[2] << 16 |
        (uint32_t)pixel[1] << 8 | pixel[0], &result) == napi_ok);
    return result;
}

static napi_value release(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    OH_Drawing_BitmapDestroy(persistent);
    return NULL;
}

static napi_value rebuild(napi_env env, napi_callback_info info) {
    (void)info;
    OH_Drawing_BitmapBuild(persistent, 2, 2, &rgba);
    uint8_t *pixels = OH_Drawing_BitmapGetPixels(persistent);
    CHECK(pixels != NULL && pixels != prior_pixels);
    OH_Drawing_CanvasBind(persistent_canvas, persistent);
    OH_Drawing_CanvasClear(persistent_canvas, 0xff103050);
    // Direct pixel writes are visible to the next native call.
    pixels[2] = 0x70;
    prior_pixels = pixels;
    napi_value result;
    CHECK(napi_create_int64(env, (intptr_t)pixels, &result) == napi_ok);
    return result;
}

static napi_value draw_destroyed(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    OH_Drawing_CanvasClear(persistent_canvas, 0xff103050);
    return NULL;
}

static napi_value exhaust(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    for (size_t i = 0; i < sizeof(large) / sizeof(large[0]); ++i) {
        large[i] = OH_Drawing_BitmapCreate();
        OH_Drawing_BitmapBuild(large[i], 2048, 2048, &rgba);
    }
    return NULL;
}

static napi_value release_large(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    for (size_t i = 0; i < sizeof(large) / sizeof(large[0]); ++i) {
        OH_Drawing_BitmapDestroy(large[i]);
    }
    return NULL;
}

static napi_value too_large(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    OH_Drawing_BitmapBuild(persistent, UINT32_MAX, UINT32_MAX, &rgba);
    return NULL;
}

static napi_value too_much_work(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    OH_Drawing_CanvasBind(persistent_canvas, large[0]);
    for (int i = 0; i < 5; ++i) {
        OH_Drawing_CanvasClear(persistent_canvas, 0xff103050);
    }
    return NULL;
}

static napi_value too_many_objects(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    for (int i = 0; i < 1024; ++i) {
        OH_Drawing_RectCreate(0.0f, 0.0f, 1.0f, 1.0f);
    }
    return NULL;
}

static napi_value init(napi_env env, napi_value exports) {
    const napi_property_descriptor fns[] = {
        { .utf8name = "render", .method = render },
        { .utf8name = "store", .method = store },
        { .utf8name = "read", .method = read_pixel },
        { .utf8name = "release", .method = release },
        { .utf8name = "rebuild", .method = rebuild },
        { .utf8name = "drawDestroyed", .method = draw_destroyed },
        { .utf8name = "exhaust", .method = exhaust },
        { .utf8name = "releaseLarge", .method = release_large },
        { .utf8name = "tooLarge", .method = too_large },
        { .utf8name = "tooMuchWork", .method = too_much_work },
        { .utf8name = "tooManyObjects", .method = too_many_objects }
    };
    CHECK(napi_define_properties(env, exports, sizeof(fns) / sizeof(fns[0]), fns) == napi_ok);
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "drawing" };

__attribute__((constructor)) static void register_module(void) {
    napi_module_register(&module);
}
