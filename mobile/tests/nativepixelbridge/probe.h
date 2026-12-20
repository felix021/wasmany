#include <multimedia/image_framework/image_pixel_map_mdk.h>
#include <napi/native_api.h>
#include <stdint.h>

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, nullptr, #expr); return nullptr; } } while (0)

constexpr unsigned width = 4;
constexpr unsigned height = 3;
constexpr unsigned pitch = width * 4;
constexpr uint32_t initial = 0xff995522;
constexpr uint32_t changed = 0xff22aacc;
