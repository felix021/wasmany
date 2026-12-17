package win32

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const d3d9GameSource = `
#include <windows.h>
#include <d3d9.h>
#include <math.h>

typedef struct {
    float x, y, z;
    DWORD color;
} Vertex9;

static LRESULT CALLBACK WndProc(HWND hWnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_DESTROY) { PostQuitMessage(0); return 0; }
    return DefWindowProcA(hWnd, msg, wp, lp);
}

int WINAPI WinMain(HINSTANCE hInst, HINSTANCE hPrev, LPSTR cmd, int show) {
    WNDCLASSEXA wc = { sizeof(WNDCLASSEXA), CS_CLASSDC, WndProc, 0, 0, hInst, NULL, NULL, NULL, NULL, "DX9Game", NULL };
    RegisterClassExA(&wc);
    HWND hWnd = CreateWindowExA(0, "DX9Game", "OpenSource D3D9 3D Starfighter", WS_OVERLAPPEDWINDOW | WS_VISIBLE, 0, 0, 640, 480, NULL, NULL, hInst, NULL);

    IDirect3D9 *d3d = Direct3DCreate9(D3D_SDK_VERSION);
    if (!d3d) return 1;
    D3DPRESENT_PARAMETERS pp = {0};
    pp.Windowed = TRUE;
    pp.SwapEffect = D3DSWAPEFFECT_DISCARD;
    pp.BackBufferWidth = 640;
    pp.BackBufferHeight = 480;
    IDirect3DDevice9 *dev = NULL;
    if (FAILED(IDirect3D9_CreateDevice(d3d, D3DADAPTER_DEFAULT, D3DDEVTYPE_HAL, hWnd, D3DCREATE_SOFTWARE_VERTEXPROCESSING, &pp, &dev))) return 2;

    IDirect3DVertexBuffer9 *vb = NULL;
    IDirect3DDevice9_CreateVertexBuffer(dev, 3 * sizeof(Vertex9), 0, D3DFVF_XYZ | D3DFVF_DIFFUSE, D3DPOOL_DEFAULT, &vb, NULL);
    void *ptr = NULL;
    IDirect3DVertexBuffer9_Lock(vb, 0, 0, &ptr, 0);
    Vertex9 verts[3] = {
        {  0.0f,  0.65f, 0.5f, 0xFFFF3366 },
        {  0.65f,-0.55f, 0.5f, 0xFF33FF99 },
        { -0.65f,-0.55f, 0.5f, 0xFF3399FF },
    };
    memcpy(ptr, verts, sizeof(verts));
    IDirect3DVertexBuffer9_Unlock(vb);

    for (int frame = 0; frame < 3; frame++) {
        MSG msg;
        while (PeekMessageA(&msg, NULL, 0, 0, PM_REMOVE)) {
            TranslateMessage(&msg);
            DispatchMessageA(&msg);
        }
        IDirect3DDevice9_Clear(dev, 0, NULL, D3DCLEAR_TARGET, 0xFF0B1120, 1.0f, 0);
        IDirect3DDevice9_BeginScene(dev);
        IDirect3DDevice9_SetStreamSource(dev, 0, vb, 0, sizeof(Vertex9));
        IDirect3DDevice9_SetFVF(dev, D3DFVF_XYZ | D3DFVF_DIFFUSE);
        IDirect3DDevice9_DrawPrimitive(dev, D3DPT_TRIANGLELIST, 0, 1);
        IDirect3DDevice9_EndScene(dev);
        IDirect3DDevice9_Present(dev, NULL, NULL, NULL, NULL);
    }
    return 0;
}
`

const d3d11GameSource = `
#define COBJMACROS
#include <windows.h>
#include <d3d11.h>
#include <d3dcompiler.h>

typedef struct {
    float pos[3];
    float col[3];
} Vertex11;

static LRESULT CALLBACK WndProc(HWND hWnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_DESTROY) { PostQuitMessage(0); return 0; }
    return DefWindowProcA(hWnd, msg, wp, lp);
}

int WINAPI WinMain(HINSTANCE hInst, HINSTANCE hPrev, LPSTR cmd, int show) {
    WNDCLASSEXA wc = { sizeof(WNDCLASSEXA), 0, WndProc, 0, 0, hInst, NULL, NULL, NULL, NULL, "DX11Game", NULL };
    RegisterClassExA(&wc);
    HWND hWnd = CreateWindowExA(0, "DX11Game", "OpenSource D3D11 3D Cube Arena", WS_OVERLAPPEDWINDOW | WS_VISIBLE, 0, 0, 640, 480, NULL, NULL, hInst, NULL);

    DXGI_SWAP_CHAIN_DESC sd = {0};
    sd.BufferCount = 1;
    sd.BufferDesc.Width = 640;
    sd.BufferDesc.Height = 480;
    sd.BufferDesc.Format = DXGI_FORMAT_R8G8B8A8_UNORM;
    sd.BufferUsage = DXGI_USAGE_RENDER_TARGET_OUTPUT;
    sd.OutputWindow = hWnd;
    sd.SampleDesc.Count = 1;
    sd.Windowed = TRUE;

    IDXGISwapChain *swap = NULL;
    ID3D11Device *dev = NULL;
    ID3D11DeviceContext *ctx = NULL;
    if (FAILED(D3D11CreateDeviceAndSwapChain(NULL, D3D_DRIVER_TYPE_HARDWARE, NULL, 0, NULL, 0, D3D11_SDK_VERSION, &sd, &swap, &dev, NULL, &ctx))) return 1;

    ID3D11Texture2D *backBuf = NULL;
    IDXGISwapChain_GetBuffer(swap, 0, &IID_ID3D11Texture2D, (void**)&backBuf);
    ID3D11RenderTargetView *rtv = NULL;
    ID3D11Device_CreateRenderTargetView(dev, (ID3D11Resource*)backBuf, NULL, &rtv);

    const char *hlsl = "struct VSIn { float3 p : POSITION; float3 c : COLOR; }; float4 main(VSIn i) : SV_POSITION { return float4(i.p, 1); }";
    ID3DBlob *vsBlob = NULL, *psBlob = NULL;
    D3DCompile(hlsl, strlen(hlsl), NULL, NULL, NULL, "main", "vs_4_0", 0, 0, &vsBlob, NULL);
    D3DCompile(hlsl, strlen(hlsl), NULL, NULL, NULL, "main", "ps_4_0", 0, 0, &psBlob, NULL);

    ID3D11VertexShader *vs = NULL;
    ID3D11PixelShader *ps = NULL;
    ID3D11Device_CreateVertexShader(dev, ID3D10Blob_GetBufferPointer(vsBlob), ID3D10Blob_GetBufferSize(vsBlob), NULL, &vs);
    ID3D11Device_CreatePixelShader(dev, ID3D10Blob_GetBufferPointer(psBlob), ID3D10Blob_GetBufferSize(psBlob), NULL, &ps);

    D3D11_INPUT_ELEMENT_DESC ied[2] = {
        { "POSITION", 0, DXGI_FORMAT_R32G32B32_FLOAT, 0, 0,  D3D11_INPUT_PER_VERTEX_DATA, 0 },
        { "COLOR",    0, DXGI_FORMAT_R32G32B32_FLOAT, 0, 12, D3D11_INPUT_PER_VERTEX_DATA, 0 },
    };
    ID3D11InputLayout *layout = NULL;
    ID3D11Device_CreateInputLayout(dev, ied, 2, ID3D10Blob_GetBufferPointer(vsBlob), ID3D10Blob_GetBufferSize(vsBlob), &layout);

    Vertex11 verts[6] = {
        {{-0.5f,  0.5f, 0.4f}, {0.95f, 0.30f, 0.45f}},
        {{ 0.5f,  0.5f, 0.4f}, {0.25f, 0.90f, 0.55f}},
        {{ 0.5f, -0.5f, 0.4f}, {0.25f, 0.65f, 0.98f}},
        {{-0.5f,  0.5f, 0.4f}, {0.95f, 0.30f, 0.45f}},
        {{ 0.5f, -0.5f, 0.4f}, {0.25f, 0.65f, 0.98f}},
        {{-0.5f, -0.5f, 0.4f}, {0.98f, 0.80f, 0.20f}},
    };
    D3D11_BUFFER_DESC bd = { sizeof(verts), D3D11_USAGE_DEFAULT, D3D11_BIND_VERTEX_BUFFER, 0, 0, 0 };
    D3D11_SUBRESOURCE_DATA initData = { verts, 0, 0 };
    ID3D11Buffer *vb = NULL;
    ID3D11Device_CreateBuffer(dev, &bd, &initData, &vb);

    for (int f = 0; f < 3; f++) {
        float clearCol[4] = { 0.05f, 0.08f, 0.16f, 1.0f };
        ID3D11DeviceContext_ClearRenderTargetView(ctx, rtv, clearCol);
        UINT stride = sizeof(Vertex11), offset = 0;
        ID3D11DeviceContext_IASetInputLayout(ctx, layout);
        ID3D11DeviceContext_IASetVertexBuffers(ctx, 0, 1, &vb, &stride, &offset);
        ID3D11DeviceContext_IASetPrimitiveTopology(ctx, D3D11_PRIMITIVE_TOPOLOGY_TRIANGLELIST);
        ID3D11DeviceContext_VSSetShader(ctx, vs, NULL, 0);
        ID3D11DeviceContext_PSSetShader(ctx, ps, NULL, 0);
        ID3D11DeviceContext_Draw(ctx, 6, 0);
        IDXGISwapChain_Present(swap, 1, 0);
    }
    return 0;
}
`

const d3d12GameSource = `
#define COBJMACROS
#include <windows.h>
#include <initguid.h>
#include <dxgi1_4.h>
#include <d3d12.h>

typedef struct {
    float pos[3];
    float col[3];
} Vertex12;

static LRESULT CALLBACK WndProc(HWND hWnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_DESTROY) { PostQuitMessage(0); return 0; }
    return DefWindowProcA(hWnd, msg, wp, lp);
}

int WINAPI WinMain(HINSTANCE hInst, HINSTANCE hPrev, LPSTR cmd, int show) {
    WNDCLASSEXA wc = { sizeof(WNDCLASSEXA), 0, WndProc, 0, 0, hInst, NULL, NULL, NULL, NULL, "DX12Game", NULL };
    RegisterClassExA(&wc);
    HWND hWnd = CreateWindowExA(0, "DX12Game", "OpenSource D3D12 Prism Runner", WS_OVERLAPPEDWINDOW | WS_VISIBLE, 0, 0, 640, 480, NULL, NULL, hInst, NULL);

    IDXGIFactory4 *factory = NULL;
    CreateDXGIFactory1(&IID_IDXGIFactory4, (void**)&factory);
    ID3D12Device *dev = NULL;
    if (FAILED(D3D12CreateDevice(NULL, D3D_FEATURE_LEVEL_11_0, &IID_ID3D12Device, (void**)&dev))) return 1;

    D3D12_COMMAND_QUEUE_DESC qd = {0};
    ID3D12CommandQueue *queue = NULL;
    ID3D12Device_CreateCommandQueue(dev, &qd, &IID_ID3D12CommandQueue, (void**)&queue);

    DXGI_SWAP_CHAIN_DESC1 sd = {0};
    sd.Width = 640; sd.Height = 480;
    sd.Format = DXGI_FORMAT_R8G8B8A8_UNORM;
    sd.SampleDesc.Count = 1;
    sd.BufferCount = 2;
    IDXGISwapChain1 *swap1 = NULL;
    IDXGIFactory4_CreateSwapChainForHwnd(factory, (IUnknown*)queue, hWnd, &sd, NULL, NULL, &swap1);

    D3D12_DESCRIPTOR_HEAP_DESC hd = { D3D12_DESCRIPTOR_HEAP_TYPE_RTV, 2, D3D12_DESCRIPTOR_HEAP_FLAG_NONE, 0 };
    ID3D12DescriptorHeap *rtvHeap = NULL;
    ID3D12Device_CreateDescriptorHeap(dev, &hd, &IID_ID3D12DescriptorHeap, (void**)&rtvHeap);

    ID3D12CommandAllocator *alloc = NULL;
    ID3D12Device_CreateCommandAllocator(dev, D3D12_COMMAND_LIST_TYPE_DIRECT, &IID_ID3D12CommandAllocator, (void**)&alloc);
    ID3D12GraphicsCommandList *cmdList = NULL;
    ID3D12Device_CreateCommandList(dev, 0, D3D12_COMMAND_LIST_TYPE_DIRECT, alloc, NULL, &IID_ID3D12GraphicsCommandList, (void**)&cmdList);

    Vertex12 verts[3] = {
        {{  0.0f,  0.7f, 0.5f }, { 0.98f, 0.35f, 0.35f }},
        {{  0.7f, -0.6f, 0.5f }, { 0.25f, 0.95f, 0.60f }},
        {{ -0.7f, -0.6f, 0.5f }, { 0.30f, 0.65f, 0.98f }},
    };
    D3D12_HEAP_PROPERTIES hp = { D3D12_HEAP_TYPE_UPLOAD, 0, 0, 1, 1 };
    D3D12_RESOURCE_DESC rd = { D3D12_RESOURCE_DIMENSION_BUFFER, 0, sizeof(verts), 1, 1, 1, DXGI_FORMAT_UNKNOWN, {1, 0}, D3D12_TEXTURE_LAYOUT_ROW_MAJOR, 0 };
    ID3D12Resource *vb = NULL;
    ID3D12Device_CreateCommittedResource(dev, &hp, 0, &rd, D3D12_RESOURCE_STATE_GENERIC_READ, NULL, &IID_ID3D12Resource, (void**)&vb);
    void *mapped = NULL;
    ID3D12Resource_Map(vb, 0, NULL, &mapped);
    memcpy(mapped, verts, sizeof(verts));
    ID3D12Resource_Unmap(vb, 0, NULL);

    D3D12_VERTEX_BUFFER_VIEW vbv = { ID3D12Resource_GetGPUVirtualAddress(vb), sizeof(verts), sizeof(Vertex12) };
    ID3D12Fence *fence = NULL;
    ID3D12Device_CreateFence(dev, 0, D3D12_FENCE_FLAG_NONE, &IID_ID3D12Fence, (void**)&fence);

    D3D12_CPU_DESCRIPTOR_HANDLE rtvHandle = { 0x50000000 };
    float clearCol[4] = { 0.06f, 0.09f, 0.18f, 1.0f };
    ID3D12GraphicsCommandList_ClearRenderTargetView(cmdList, rtvHandle, clearCol, 0, NULL);
    ID3D12GraphicsCommandList_IASetPrimitiveTopology(cmdList, D3D_PRIMITIVE_TOPOLOGY_TRIANGLELIST);
    ID3D12GraphicsCommandList_IASetVertexBuffers(cmdList, 0, 1, &vbv);
    ID3D12GraphicsCommandList_DrawInstanced(cmdList, 3, 1, 0, 0);
    ID3D12GraphicsCommandList_Close(cmdList);
    ID3D12CommandList *lists[1] = { (ID3D12CommandList*)cmdList };
    ID3D12CommandQueue_ExecuteCommandLists(queue, 1, lists);
    ID3D12CommandQueue_Signal(queue, fence, 1);
    IDXGISwapChain1_Present(swap1, 1, 0);
    return 0;
}
`

func countRenderedCenterPixels(fb []byte, w, h int32, bgR, bgG, bgB byte) int {
	nonBg := 0
	for y := h / 4; y < (h*3)/4; y++ {
		for x := w / 4; x < (w*3)/4; x++ {
			i := (int(y)*int(w) + int(x)) * 4
			dr := int(fb[i+0]) - int(bgR)
			dg := int(fb[i+1]) - int(bgG)
			db := int(fb[i+2]) - int(bgB)
			if dr*dr+dg*dg+db*db > 400 {
				nonBg++
			}
		}
	}
	return nonBg
}

func TestWin32AndWin64DirectX9_11_12Games(t *testing.T) {
	if _, err := exec.LookPath("i686-w64-mingw32-gcc"); err != nil {
		t.Skip("i686-w64-mingw32-gcc not installed; skipping cross-compiled DirectX test")
	}
	if _, err := exec.LookPath("x86_64-w64-mingw32-gcc"); err != nil {
		t.Skip("x86_64-w64-mingw32-gcc not installed; skipping cross-compiled DirectX test")
	}
	tmp := t.TempDir()

	// 1. Win32 (32-bit i686 PE32) DirectX 9 3D Game!
	c9 := filepath.Join(tmp, "dx9.c")
	exe9 := filepath.Join(tmp, "dx9_win32.exe")
	_ = os.WriteFile(c9, []byte(d3d9GameSource), 0644)
	if out, err := exec.Command("i686-w64-mingw32-gcc", "-O2", c9, "-ld3d9", "-lgdi32", "-luser32", "-o", exe9).CombinedOutput(); err != nil {
		t.Fatalf("compile Win32 D3D9 failed: %v: %s", err, string(out))
	}
	b9, _ := os.ReadFile(exe9)
	rt9, err := NewRuntime(b9, "dx9_win32.exe", nil)
	if err != nil {
		t.Fatalf("NewRuntime D3D9: %v", err)
	}
	if err := rt9.Boot(); err != nil {
		t.Fatalf("Boot D3D9 failed: %v", err)
	}
	ui9 := rt9.ExportUI()
	lit9 := countRenderedCenterPixels(rt9.Framebuffer, rt9.SurfaceW, rt9.SurfaceH, 0x0B, 0x11, 0x20)
	t.Logf("[Win32 DirectX 9] arch=%s api=%s title=%q frames=%d steps=%d litPixels=%d", ui9.Arch, ui9.GraphicsAPI, ui9.WindowTitle, ui9.FrameCount, ui9.Steps, lit9)
	if ui9.Arch != "win32" || ui9.GraphicsAPI != "d3d9" || lit9 < 5000 {
		t.Fatalf("D3D9 failed pixel verification: api=%s litPixels=%d", ui9.GraphicsAPI, lit9)
	}

	// 2. Win64 (64-bit x86_64 PE32+) DirectX 11 3D Game!
	c11 := filepath.Join(tmp, "dx11.c")
	exe11 := filepath.Join(tmp, "dx11_win64.exe")
	_ = os.WriteFile(c11, []byte(d3d11GameSource), 0644)
	if out, err := exec.Command("x86_64-w64-mingw32-gcc", "-O2", c11, "-ld3d11", "-ldxgi", "-ld3dcompiler", "-luuid", "-lgdi32", "-luser32", "-o", exe11).CombinedOutput(); err != nil {
		t.Fatalf("compile Win64 D3D11 failed: %v: %s", err, string(out))
	}
	b11, _ := os.ReadFile(exe11)
	rt11, err := NewRuntime(b11, "dx11_win64.exe", nil)
	if err != nil {
		t.Fatalf("NewRuntime D3D11: %v", err)
	}
	if err := rt11.Boot(); err != nil {
		t.Fatalf("Boot D3D11 failed: %v", err)
	}
	ui11 := rt11.ExportUI()
	lit11 := countRenderedCenterPixels(rt11.Framebuffer, rt11.SurfaceW, rt11.SurfaceH, 13, 20, 41)
	t.Logf("[Win64 DirectX 11] arch=%s api=%s title=%q frames=%d steps=%d litPixels=%d", ui11.Arch, ui11.GraphicsAPI, ui11.WindowTitle, ui11.FrameCount, ui11.Steps, lit11)
	if ui11.Arch != "win64" || ui11.GraphicsAPI != "d3d11" || lit11 < 5000 {
		t.Fatalf("D3D11 failed pixel verification: api=%s litPixels=%d", ui11.GraphicsAPI, lit11)
	}

	// 3. Win64 (64-bit x86_64 PE32+) DirectX 12 3D Game!
	c12 := filepath.Join(tmp, "dx12.c")
	exe12 := filepath.Join(tmp, "dx12_win64.exe")
	_ = os.WriteFile(c12, []byte(d3d12GameSource), 0644)
	if out, err := exec.Command("x86_64-w64-mingw32-gcc", "-O2", c12, "-ld3d12", "-ldxgi", "-luuid", "-lgdi32", "-luser32", "-o", exe12).CombinedOutput(); err != nil {
		t.Fatalf("compile Win64 D3D12 failed: %v: %s", err, string(out))
	}
	b12, _ := os.ReadFile(exe12)
	rt12, err := NewRuntime(b12, "dx12_win64.exe", nil)
	if err != nil {
		t.Fatalf("NewRuntime D3D12: %v", err)
	}
	if err := rt12.Boot(); err != nil {
		t.Fatalf("Boot D3D12 failed: %v", err)
	}
	ui12 := rt12.ExportUI()
	lit12 := countRenderedCenterPixels(rt12.Framebuffer, rt12.SurfaceW, rt12.SurfaceH, 15, 23, 46)
	t.Logf("[Win64 DirectX 12] arch=%s api=%s title=%q frames=%d steps=%d litPixels=%d", ui12.Arch, ui12.GraphicsAPI, ui12.WindowTitle, ui12.FrameCount, ui12.Steps, lit12)
	if ui12.Arch != "win64" || ui12.GraphicsAPI != "d3d12" || lit12 < 5000 || !strings.Contains(ui12.WindowTitle, "D3D12") {
		t.Fatalf("D3D12 failed pixel verification: api=%s litPixels=%d title=%q", ui12.GraphicsAPI, lit12, ui12.WindowTitle)
	}
}
