#ifndef WASMANY_CORE_H
#define WASMANY_CORE_H

#include <stdint.h>

// Implemented in Go (cmd/wasmany-mobile-ios) and linked statically via Vendor/libwasmany_ios.a
extern int WasmAnyStartLocalServer(char* webDir, char* inboxDir);
extern char* WasmAnyRegisterLocalFile(char* name, char* path);
extern void WasmAnyStopLocalServer(void);

#endif
