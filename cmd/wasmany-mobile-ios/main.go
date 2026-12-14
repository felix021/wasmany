package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"log"
	"os"
	"sync"

	"github.com/felix021/wasmany/pkg/server"
)

var (
	instMu sync.Mutex
	inst   *server.Instance
)

//export WasmAnyStartLocalServer
func WasmAnyStartLocalServer(webDirC *C.char, inboxDirC *C.char) C.int {
	webDir := C.GoString(webDirC)
	inboxDir := ""
	if inboxDirC != nil {
		inboxDir = C.GoString(inboxDirC)
	}

	instMu.Lock()
	defer instMu.Unlock()
	if inst != nil {
		return C.int(inst.Port())
	}

	polCfg := server.DefaultNetPolicyConfig()
	polCfg.AllowPrivate = true
	pol, err := server.CompileNetPolicy(polCfg)
	if err != nil {
		log.Printf("[wasmany-ios] policy error: %v", err)
		return -1
	}

	mounts := map[string]string{}
	if inboxDir != "" {
		_ = os.MkdirAll(inboxDir, 0o700)
		mounts["/local-inbox"] = inboxDir
	}

	srv, err := server.StartLocal(server.Options{
		Addr:   "127.0.0.1:0",
		WebDir: webDir,
		Policy: pol,
		Mounts: mounts,
	})
	if err != nil {
		log.Printf("[wasmany-ios] start local server error: %v", err)
		return -1
	}
	inst = srv
	return C.int(srv.Port())
}

//export WasmAnyRegisterLocalFile
func WasmAnyRegisterLocalFile(nameC *C.char, pathC *C.char) *C.char {
	instMu.Lock()
	srv := inst
	instMu.Unlock()
	if srv == nil {
		return nil
	}
	u := srv.RegisterLocalFile(C.GoString(nameC), C.GoString(pathC))
	return C.CString(u)
}

//export WasmAnyStopLocalServer
func WasmAnyStopLocalServer() {
	instMu.Lock()
	srv := inst
	inst = nil
	instMu.Unlock()
	if srv != nil {
		srv.Close()
	}
}

func main() {}
