GO ?= go
CLANGXX ?= clang++
WASM_LD ?= wasm-ld
LLVM_OBJDUMP ?= llvm-objdump
WASM_OPT ?= $(shell command -v wasm-opt 2>/dev/null || { [ -x "$$HOME/.local/bin/wasm-opt" ] && echo "$$HOME/.local/bin/wasm-opt"; })
WASM_OPT_FLAGS ?= -Oz --enable-bulk-memory --enable-sign-ext --enable-mutable-globals --enable-nontrapping-float-to-int

.PHONY: all build-arm64-core build-dalvik-core build-wasm build-wasm-unified build-server build-cli build-android build-ios test dev clean

all: build-wasm build-server build-cli

build-arm64-core:
	@mkdir -p /tmp/wasmany-cpp-obj
	$(CLANGXX) --target=wasm32 -std=c++17 -O3 -Wall -Wextra -nostdlib -fno-exceptions -fno-rtti -fno-builtin \
		-c pkg/cpu/arm64cpp/arm64_interp.cpp -o /tmp/wasmany-cpp-obj/arm64_interp.o
	$(CLANGXX) --target=wasm32 -std=c++17 -Os -Wall -Wextra -nostdlib -fno-exceptions -fno-rtti -fno-builtin \
		-c pkg/cpu/arm64cpp/arm64_dbt.cpp -o /tmp/wasmany-cpp-obj/arm64_dbt.o
	$(WASM_LD) --no-entry --import-memory --initial-memory=65536 -z stack-size=0 --strip-all \
		--export=__stack_pointer \
		--export=wasmany_arm64_run \
		--export=wasmany_dbt_compile \
		--export=wasmany_profile_mark \
		--export=wasmany_mem_r8 --export=wasmany_mem_r16 --export=wasmany_mem_r32 --export=wasmany_mem_r64 \
		--export=wasmany_mem_w8 --export=wasmany_mem_w16 --export=wasmany_mem_w32 --export=wasmany_mem_w64 \
		-o web/runtime/arm64_core.wasm /tmp/wasmany-cpp-obj/arm64_interp.o /tmp/wasmany-cpp-obj/arm64_dbt.o
	@if $(LLVM_OBJDUMP) -h web/runtime/arm64_core.wasm | grep -qw DATA; then \
		echo "ERROR: arm64_core.wasm contains forbidden static DATA segments!" >&2; exit 1; \
	fi
	gzip -9 -k -f web/runtime/arm64_core.wasm
	@rm -rf /tmp/wasmany-cpp-obj

build-dalvik-core:
	@mkdir -p /tmp/wasmany-dalvik-obj
	$(CLANGXX) --target=wasm32 -std=c++17 -O3 -Wall -Wextra -nostdlib -fno-exceptions -fno-rtti -fno-builtin \
		-c pkg/cpu/dalvikcpp/dalvik_interp.cpp -o /tmp/wasmany-dalvik-obj/dalvik_interp.o
	$(CLANGXX) --target=wasm32 -std=c++17 -Os -Wall -Wextra -nostdlib -fno-exceptions -fno-rtti -fno-builtin \
		-c pkg/cpu/dalvikcpp/dalvik_dbt.cpp -o /tmp/wasmany-dalvik-obj/dalvik_dbt.o
	$(WASM_LD) --no-entry --import-memory --initial-memory=65536 -z stack-size=0 --strip-all \
		--export=__stack_pointer \
		--export=wasmany_dalvik_run \
		--export=wasmany_dalvik_find_arr \
		--export=wasmany_dalvik_dbt_compile \
		--export=wasmany_dalvik_profile_mark \
		-o web/runtime/dalvik_core.wasm /tmp/wasmany-dalvik-obj/dalvik_interp.o /tmp/wasmany-dalvik-obj/dalvik_dbt.o
	@if $(LLVM_OBJDUMP) -h web/runtime/dalvik_core.wasm | grep -qw DATA; then \
		echo "ERROR: dalvik_core.wasm contains forbidden static DATA segments!" >&2; exit 1; \
	fi
	gzip -9 -k -f web/runtime/dalvik_core.wasm
	@rm -rf /tmp/wasmany-dalvik-obj

build-wasm: build-arm64-core build-dalvik-core
	GOOS=js GOARCH=wasm $(GO) build -tags wasmany_android -trimpath -ldflags="-s -w" -o web/runtime/wasmany-android.wasm ./cmd/wasmany-wasm
	GOOS=js GOARCH=wasm $(GO) build -tags wasmany_ios -trimpath -ldflags="-s -w" -o web/runtime/wasmany-ios.wasm ./cmd/wasmany-wasm
	@if [ -n "$(WASM_OPT)" ]; then \
		echo "==> Optimizing split Wasm binaries with $(WASM_OPT) $(WASM_OPT_FLAGS)..."; \
		$(WASM_OPT) $(WASM_OPT_FLAGS) web/runtime/wasmany-android.wasm -o web/runtime/wasmany-android.wasm.opt && mv web/runtime/wasmany-android.wasm.opt web/runtime/wasmany-android.wasm; \
		$(WASM_OPT) $(WASM_OPT_FLAGS) web/runtime/wasmany-ios.wasm -o web/runtime/wasmany-ios.wasm.opt && mv web/runtime/wasmany-ios.wasm.opt web/runtime/wasmany-ios.wasm; \
	else \
		echo "==> wasm-opt not found in PATH; skipping Binaryen -Oz pass"; \
	fi
	gzip -9 -k -f web/runtime/wasmany-android.wasm web/runtime/wasmany-ios.wasm

build-wasm-unified: build-arm64-core build-dalvik-core
	GOOS=js GOARCH=wasm $(GO) build -trimpath -ldflags="-s -w" -o web/runtime/wasmany.wasm ./cmd/wasmany-wasm
	@if [ -n "$(WASM_OPT)" ]; then \
		$(WASM_OPT) $(WASM_OPT_FLAGS) web/runtime/wasmany.wasm -o web/runtime/wasmany.wasm.opt && mv web/runtime/wasmany.wasm.opt web/runtime/wasmany.wasm; \
	fi
	gzip -9 -k -f web/runtime/wasmany.wasm

build-server:
	$(GO) build -ldflags="-s -w" -o bin/wasmany-server ./cmd/wasmany-server

build-cli:
	$(GO) build -ldflags="-s -w" -o bin/wasmany-cli ./cmd/wasmany-cli

build-android: build-wasm
	GO=$(GO) ./mobile/android/build.sh

build-ios: build-wasm
	GO=$(GO) ./mobile/ios/build.sh

test:
	$(GO) test ./...

dev: build-wasm build-server
	./bin/wasmany-server -addr :8080 -web ./web

clean:
	rm -rf bin/ dist/ mobile/ios/Vendor/ \
		web/runtime/wasmany.wasm web/runtime/wasmany.wasm.gz \
		web/runtime/wasmany-android.wasm web/runtime/wasmany-android.wasm.gz \
		web/runtime/wasmany-ios.wasm web/runtime/wasmany-ios.wasm.gz \
		web/runtime/arm64_core.wasm web/runtime/arm64_core.wasm.gz \
		web/runtime/dalvik_core.wasm web/runtime/dalvik_core.wasm.gz
