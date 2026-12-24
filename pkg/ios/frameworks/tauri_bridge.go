package frameworks

import (
	"encoding/json"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func swiftDecodeStr(rt *objc.Runtime, lo, hi uint64) string {
	if (hi & (1 << 61)) != 0 {
		n := int((hi >> 56) & 0x0f)
		if n > 15 {
			n = 15
		}
		var buf [16]byte
		for i := 0; i < 8; i++ {
			buf[i] = byte(lo >> (i * 8))
			buf[8+i] = byte(hi >> (i * 8))
		}
		return string(buf[:n])
	}
	if hi == 0 {
		return ""
	}
	addr := hi & 0x0000ffffffffffff
	if (hi&(1<<62)) != 0 || rt.GetHostObj(addr) != nil {
		return rt.GoString(addr)
	}
	n := int(lo & 0x0000ffffffffffff)
	if n > 0 && n < 1<<20 && addr != 0 {
		return string(rt.Mem.ReadBytes(addr+32, uint64(n)))
	}
	return ""
}

func swiftEncodeStr(rt *objc.Runtime, s string) (uint64, uint64) {
	b := []byte(s)
	isASCII := true
	for _, c := range b {
		if c >= 0x80 {
			isASCII = false
			break
		}
	}
	if len(b) <= 15 {
		var lo, hi uint64
		for i := 0; i < len(b) && i < 8; i++ {
			lo |= uint64(b[i]) << (i * 8)
		}
		for i := 8; i < len(b); i++ {
			hi |= uint64(b[i]) << ((i - 8) * 8)
		}
		tag := uint64(0xA0 | len(b))
		if isASCII {
			tag = uint64(0xE0 | len(b))
		}
		hi |= tag << 56
		return lo, hi
	}
	buf := rt.Mem.Calloc(1, uint64(len(b))+33)
	_ = rt.Mem.WriteBytes(buf+32, b)
	lo := uint64(len(b)) | (1 << 62)
	if isASCII {
		lo |= 1 << 63
	}
	hi := buf | (1 << 63)
	return lo, hi
}

func callTauriInvokeSendResponse(rt *objc.Runtime, sendFn, sendCtx, callbackID uint64, respJSON string) {
	if sendFn == 0 {
		return
	}
	lo, hi := swiftEncodeStr(rt, respJSON)
	savedX20 := rt.CPU.X[20]
	rt.CPU.X[20] = sendCtx
	_, _ = rt.CPU.Call(sendFn, callbackID, lo, hi)
	rt.CPU.X[20] = savedX20
}

// RegisterGuestPluginBridges binds native UIKit bridges (such as UIAlertController
// modal presentation) onto Tauri v2 iOS Swift plugins when present in the guest Mach-O.
func (e *Env) RegisterGuestPluginBridges() {
	rt := e.RT
	if rt == nil {
		return
	}
	if rt.Classes["_TtC19tauri_plugin_dialog12DialogPlugin"] != nil {
		rt.AddMethod("_TtC19tauri_plugin_dialog12DialogPlugin", "showMessageDialog:error:", func(rt *objc.Runtime, self uint64, sel string) {
			inv := rt.CPU.X[2]
			if errOut := rt.CPU.X[3]; errOut != 0 {
				rt.Mem.Write64(errOut, 0)
			}
			if inv == 0 {
				rt.CPU.X[0] = 1
				return
			}
			callbackID := rt.Mem.Read64(inv + 24)
			dataStr := swiftDecodeStr(rt, rt.Mem.Read64(inv+40), rt.Mem.Read64(inv+48))
			sendFn := rt.Mem.Read64(inv + 56)
			sendCtx := rt.Mem.Read64(inv + 64)
			// Bump Swift heap refcounts on invoke & closure box so deferred alert tap stays valid.
			if inv > 0x100000000 {
				rt.Mem.Write64(inv+8, rt.Mem.Read64(inv+8)+(4<<32))
			}
			if sendCtx > 0x100000000 {
				rt.Mem.Write64(sendCtx+8, rt.Mem.Read64(sendCtx+8)+(4<<32))
			}

			var payload struct {
				Title             string  `json:"title"`
				Message           string  `json:"message"`
				OkButtonLabel     *string `json:"okButtonLabel"`
				NoButtonLabel     *string `json:"noButtonLabel"`
				CancelButtonLabel *string `json:"cancelButtonLabel"`
			}
			_ = json.Unmarshal([]byte(dataStr), &payload)
			if payload.Title == "" {
				payload.Title = e.AppName
			}
			okLabel := "OK"
			if payload.OkButtonLabel != nil && *payload.OkButtonLabel != "" {
				okLabel = *payload.OkButtonLabel
			}

			alertPtr := rt.AllocHostObj("UIAlertController", nil)
			avc := e.getVC(alertPtr)
			avc.AlertTitle = payload.Title
			avc.AlertMessage = payload.Message

			addAct := func(label string, style int64, valueStr string, cancelled bool) {
				respBytes, _ := json.Marshal(map[string]any{
					"value":     valueStr,
					"cancelled": cancelled,
				})
				respJSON := string(respBytes)
				actPtr := rt.AllocHostObj("UIAlertAction", &UIAlertActionData{
					Title: label,
					Style: style,
					HostFn: func() {
						callTauriInvokeSendResponse(rt, sendFn, sendCtx, callbackID, respJSON)
					},
				})
				avc.AlertActions = append(avc.AlertActions, actPtr)
			}

			if payload.CancelButtonLabel != nil && *payload.CancelButtonLabel != "" {
				addAct(*payload.CancelButtonLabel, 1, *payload.CancelButtonLabel, true)
			}
			if payload.NoButtonLabel != nil && *payload.NoButtonLabel != "" {
				addAct(*payload.NoButtonLabel, 0, *payload.NoButtonLabel, false)
			}
			addAct(okLabel, 0, okLabel, false)

			e.alertSerial++
			e.ActiveAlert = alertPtr
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
			rt.CPU.X[0] = 1
		})
	}
	if openerCls := rt.Classes["_TtC19tauri_plugin_opener12OpenerPlugin"]; openerCls != nil {
		for _, selName := range []string{"openUrl:error:", "open:error:"} {
			if openerCls.Methods[selName] != nil {
				rt.AddMethod("_TtC19tauri_plugin_opener12OpenerPlugin", selName, func(rt *objc.Runtime, self uint64, sel string) {
					inv := rt.CPU.X[2]
					if errOut := rt.CPU.X[3]; errOut != 0 {
						rt.Mem.Write64(errOut, 0)
					}
					if inv != 0 {
						callbackID := rt.Mem.Read64(inv + 24)
						dataStr := swiftDecodeStr(rt, rt.Mem.Read64(inv+40), rt.Mem.Read64(inv+48))
						sendFn := rt.Mem.Read64(inv + 56)
						sendCtx := rt.Mem.Read64(inv + 64)
						var p struct {
							URL string `json:"url"`
						}
						_ = json.Unmarshal([]byte(dataStr), &p)
						if p.URL != "" && e.OnOpenURL != nil {
							e.OnOpenURL(p.URL)
						}
						callTauriInvokeSendResponse(rt, sendFn, sendCtx, callbackID, "null")
					}
					rt.CPU.X[0] = 1
				})
			}
		}
	}
	// Graceful cancellation responses for file picker & barcode scanner plugin commands in browser sandbox
	if dialogCls := rt.Classes["_TtC19tauri_plugin_dialog12DialogPlugin"]; dialogCls != nil {
		for _, selName := range []string{"showFilePicker:error:", "showOpenDialog:error:", "showSaveDialog:error:"} {
			if dialogCls.Methods[selName] != nil {
				rt.AddMethod("_TtC19tauri_plugin_dialog12DialogPlugin", selName, func(rt *objc.Runtime, self uint64, sel string) {
					inv := rt.CPU.X[2]
					if errOut := rt.CPU.X[3]; errOut != 0 {
						rt.Mem.Write64(errOut, 0)
					}
					if inv != 0 {
						callbackID := rt.Mem.Read64(inv + 24)
						sendFn := rt.Mem.Read64(inv + 56)
						sendCtx := rt.Mem.Read64(inv + 64)
						callTauriInvokeSendResponse(rt, sendFn, sendCtx, callbackID, "null")
					}
					rt.CPU.X[0] = 1
				})
			}
		}
	}
	if scanCls := rt.Classes["_TtC28tauri_plugin_barcode_scanner20BarcodeScannerPlugin"]; scanCls != nil {
		for _, selName := range []string{"scan:error:", "cancel:error:", "checkPermissions:error:", "requestPermissions:error:"} {
			if scanCls.Methods[selName] != nil {
				sName := selName
				rt.AddMethod("_TtC28tauri_plugin_barcode_scanner20BarcodeScannerPlugin", sName, func(rt *objc.Runtime, self uint64, sel string) {
					inv := rt.CPU.X[2]
					errOut := rt.CPU.X[3]
					if sName == "scan:error:" {
						// Reject scan via Swift @objc throws ABI (returns NO with *error populated so Tauri invokes error callback).
						if errOut != 0 {
							rt.Mem.Write64(errOut, e.MakeNSError("TauriBarcodeScanner", 1, "camera permission denied"))
						}
						rt.CPU.X[0] = 0
						return
					}
					if errOut != 0 {
						rt.Mem.Write64(errOut, 0)
					}
					if inv != 0 {
						callbackID := rt.Mem.Read64(inv + 24)
						sendFn := rt.Mem.Read64(inv + 56)
						sendCtx := rt.Mem.Read64(inv + 64)
						resp := `{"camera":"denied"}`
						if sName == "cancel:error:" {
							resp = "null"
						}
						callTauriInvokeSendResponse(rt, sendFn, sendCtx, callbackID, resp)
					}
					rt.CPU.X[0] = 1
				})
			}
		}
	}
}
