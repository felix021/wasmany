package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/felix021/wasmany/pkg/server"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "Local loopback listen address")
	apkPath := flag.String("apk", "", "Path to host Android base.apk containing assets/web")
	webDir := flag.String("web", "", "Fallback directory containing web/ assets")
	inboxDir := flag.String("inbox-dir", "", "Optional directory mounted at /local-inbox for Android Open-With files")
	allowPrivate := flag.Bool("allow-private", true, "Allow on-device relay to reach phone's LAN (loopback & cloud metadata still blocked)")
	flag.Parse()

	polCfg := server.DefaultNetPolicyConfig()
	polCfg.AllowPrivate = *allowPrivate
	pol, err := server.CompileNetPolicy(polCfg)
	if err != nil {
		log.Fatalf("policy: %v", err)
	}

	opts := server.Options{
		Addr:   *addr,
		WebDir: *webDir,
		Policy: pol,
		Mounts: map[string]string{},
	}
	if *inboxDir != "" {
		_ = os.MkdirAll(*inboxDir, 0o700)
		opts.Mounts["/local-inbox"] = *inboxDir
	}

	var zipCloser io.Closer
	if *apkPath != "" {
		subFS, closer, err := server.OpenAPKWebFS(*apkPath, "assets/web")
		if err != nil {
			log.Fatalf("open apk web assets %s: %v", *apkPath, err)
		}
		zipCloser = closer
		opts.WebFS = subFS
	}

	inst, err := server.StartLocal(opts)
	if err != nil {
		if zipCloser != nil {
			_ = zipCloser.Close()
		}
		log.Fatalf("start local server: %v", err)
	}
	defer func() {
		inst.Close()
		if zipCloser != nil {
			_ = zipCloser.Close()
		}
	}()

	// Signal host Android MainActivity with the dynamically bound loopback URL.
	fmt.Printf("WASMANY_READY http://127.0.0.1:%d\n", inst.Port())
	_ = os.Stdout.Sync()

	// Exit cleanly on SIGINT/SIGTERM (sent by Android Activity.onDestroy() via Process.destroy()).
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
}
