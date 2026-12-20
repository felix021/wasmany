/* Minimal declarations so this test also builds without the OpenHarmony SDK. */
typedef struct OH_Drawing_Bitmap OH_Drawing_Bitmap;
typedef struct OH_Drawing_Canvas OH_Drawing_Canvas;
typedef struct OH_Drawing_Brush OH_Drawing_Brush;
typedef struct OH_Drawing_Rect OH_Drawing_Rect;

enum { COLOR_FORMAT_RGBA_8888 = 4, COLOR_FORMAT_BGRA_8888 = 5 };
enum { ALPHA_FORMAT_OPAQUE = 1, ALPHA_FORMAT_PREMUL = 2 };
typedef struct { int colorFormat; int alphaFormat; } OH_Drawing_BitmapFormat;

OH_Drawing_Bitmap *OH_Drawing_BitmapCreate(void);
void OH_Drawing_BitmapBuild(OH_Drawing_Bitmap *, uint32_t, uint32_t, const OH_Drawing_BitmapFormat *);
uint32_t OH_Drawing_BitmapGetWidth(OH_Drawing_Bitmap *);
uint32_t OH_Drawing_BitmapGetHeight(OH_Drawing_Bitmap *);
void *OH_Drawing_BitmapGetPixels(OH_Drawing_Bitmap *);
void OH_Drawing_BitmapDestroy(OH_Drawing_Bitmap *);

OH_Drawing_Canvas *OH_Drawing_CanvasCreate(void);
void OH_Drawing_CanvasBind(OH_Drawing_Canvas *, OH_Drawing_Bitmap *);
void OH_Drawing_CanvasClear(OH_Drawing_Canvas *, uint32_t);
void OH_Drawing_CanvasDrawRect(OH_Drawing_Canvas *, const OH_Drawing_Rect *);
void OH_Drawing_CanvasAttachBrush(OH_Drawing_Canvas *, const OH_Drawing_Brush *);
void OH_Drawing_CanvasDetachBrush(OH_Drawing_Canvas *);
void OH_Drawing_CanvasDestroy(OH_Drawing_Canvas *);

OH_Drawing_Brush *OH_Drawing_BrushCreate(void);
void OH_Drawing_BrushSetColor(OH_Drawing_Brush *, uint32_t);
uint32_t OH_Drawing_BrushGetColor(const OH_Drawing_Brush *);
void OH_Drawing_BrushSetAntiAlias(OH_Drawing_Brush *, bool);
bool OH_Drawing_BrushIsAntiAlias(const OH_Drawing_Brush *);
void OH_Drawing_BrushDestroy(OH_Drawing_Brush *);

OH_Drawing_Rect *OH_Drawing_RectCreate(float, float, float, float);
void OH_Drawing_RectDestroy(OH_Drawing_Rect *);
uint32_t OH_Drawing_ColorSetArgb(uint8_t, uint8_t, uint8_t, uint8_t);
