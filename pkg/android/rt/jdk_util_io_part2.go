package rt

import (
	"bufio"
	"bytes"
	"fmt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"io"
	"math"
	"path"
	"strings"
	"time"
)

type ioInStream struct {
	r io.Reader
}

func (s *ioInStream) Read(p []byte) (int, error) {
	if s == nil || s.r == nil {
		return 0, io.EOF
	}
	return s.r.Read(p)
}

func (e *Env) registerJavaIO() {
	v := e.VM
	v.RegisterHostClass("Ljava/io/File;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/io/File;", "separator", "Ljava/lang/String;", vm.RefVal(v.NewString("/")))
	v.RegisterStaticField("Ljava/io/File;", "separatorChar", "C", vm.IntVal('/'))

	filePath := func(o *vm.Object) string {
		if o == nil {
			return ""
		}
		s, _ := o.Data.(string)
		return s
	}
	v.RegisterNative("Ljava/io/File;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = e.VFS.Norm(v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = e.VFS.Norm(path.Join(v.GoString(args[0].Ref), v.GoString(args[1].Ref)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "<init>", "(Ljava/io/File;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = e.VFS.Norm(path.Join(filePath(args[0].Ref), v.GoString(args[1].Ref)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "getAbsolutePath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getCanonicalPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(path.Base(filePath(self)))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getParent", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(path.Dir(filePath(self)))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getParentFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", path.Dir(filePath(self)))), nil
	})
	v.RegisterNative("Ljava/io/File;", "exists", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, _ := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/io/File;", "isDirectory", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, isDir := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok && isDir), nil
	})
	v.RegisterNative("Ljava/io/File;", "isFile", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, isDir := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok && !isDir), nil
	})
	v.RegisterNative("Ljava/io/File;", "canRead", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ok, _ := e.VFS.Exists(filePath(self))
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/io/File;", "canWrite", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(self)
		// On non-rooted Android, only the app's own data directory, external storage, and tmp are writable.
		writable := strings.HasPrefix(p, e.VFS.DataDir) ||
			strings.HasPrefix(p, "/data/data/"+e.PkgName) ||
			strings.HasPrefix(p, "/sdcard") ||
			strings.HasPrefix(p, "/storage/emulated/0") ||
			strings.HasPrefix(p, "/tmp")
		return vm.BoolVal(writable), nil
	})
	v.RegisterNative("Ljava/io/File;", "length", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, ok := e.VFS.ReadFileView(filePath(self)); ok {
			return vm.LongVal(int64(len(b))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/io/File;", "lastModified", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Now().UnixMilli()), nil
	})
	v.RegisterNative("Ljava/io/File;", "mkdir", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.VFS.MkdirAll(filePath(self))
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "mkdirs", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.VFS.MkdirAll(filePath(self))
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "createNewFile", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(self)
		if ok, _ := e.VFS.Exists(p); ok {
			return vm.BoolVal(false), nil
		}
		_ = e.VFS.WriteFile(p, nil)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "delete", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.VFS.Remove(filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "renameTo", "(Ljava/io/File;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src, dst := filePath(self), filePath(args[0].Ref)
		if b, ok := e.VFS.ReadFile(src); ok {
			_ = e.VFS.WriteFile(dst, b)
			e.VFS.Remove(src)
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/io/File;", "list", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		names := e.VFS.ListDir(filePath(self))
		arr := v.NewArray("[Ljava/lang/String;", len(names))
		for i, n := range names {
			arr.Refs()[i] = v.NewString(n)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "listFiles", "()[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		arr := v.NewArray("[Ljava/io/File;", len(names))
		for i, n := range names {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/io/File;", path.Join(base, n))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "listFiles", "(Ljava/io/FileFilter;)[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		filter := args[0].Ref
		var kept []*vm.Object
		for _, n := range names {
			fo := v.NewObjectWithData("Ljava/io/File;", path.Join(base, n))
			if filter == nil {
				kept = append(kept, fo)
			} else if okVal, exc := v.CallVirtual(filter, "accept", "(Ljava/io/File;)Z", vm.RefVal(fo)); exc == nil && okVal.Bool() {
				kept = append(kept, fo)
			}
		}
		arr := v.NewArray("[Ljava/io/File;", len(kept))
		copy(arr.Refs(), kept)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "listFiles", "(Ljava/io/FilenameFilter;)[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		filter := args[0].Ref
		var kept []*vm.Object
		for _, n := range names {
			if filter == nil {
				kept = append(kept, v.NewObjectWithData("Ljava/io/File;", path.Join(base, n)))
			} else if okVal, exc := v.CallVirtual(filter, "accept", "(Ljava/io/File;Ljava/lang/String;)Z", vm.RefVal(self), vm.RefVal(v.NewString(n))); exc == nil && okVal.Bool() {
				kept = append(kept, v.NewObjectWithData("Ljava/io/File;", path.Join(base, n)))
			}
		}
		arr := v.NewArray("[Ljava/io/File;", len(kept))
		copy(arr.Refs(), kept)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "list", "(Ljava/io/FilenameFilter;)[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := filePath(self)
		names := e.VFS.ListDir(base)
		filter := args[0].Ref
		var kept []*vm.Object
		for _, n := range names {
			if filter == nil {
				kept = append(kept, v.NewString(n))
			} else if okVal, exc := v.CallVirtual(filter, "accept", "(Ljava/io/File;Ljava/lang/String;)Z", vm.RefVal(self), vm.RefVal(v.NewString(n))); exc == nil && okVal.Bool() {
				kept = append(kept, v.NewString(n))
			}
		}
		arr := v.NewArray("[Ljava/lang/String;", len(kept))
		copy(arr.Refs(), kept)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/io/File;", "getAbsoluteFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getCanonicalFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "setLastModified", "(J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "isAbsolute", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.HasPrefix(filePath(self), "/")), nil
	})
	v.RegisterNative("Ljava/io/File;", "isHidden", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.HasPrefix(path.Base(filePath(self)), ".")), nil
	})
	v.RegisterNative("Ljava/io/File;", "canExecute", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/io/File;", "deleteOnExit", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/File;", "toURI", "()Ljava/net/URI;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/net/URI;", "file://"+filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "toURL", "()Ljava/net/URL;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/net/URL;", "file://"+filePath(self))), nil
	})
	v.RegisterNative("Ljava/io/File;", "getTotalSpace", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(4 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/io/File;", "createTempFile", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prefix := "tmp"
		suffix := ".tmp"
		dir := e.VFS.DataDir + "/cache"
		if len(args) >= 1 && args[0].Ref != nil {
			prefix = v.GoString(args[0].Ref)
		}
		if len(args) >= 2 && args[1].Ref != nil {
			suffix = v.GoString(args[1].Ref)
		}
		if len(args) >= 3 && args[2].Ref != nil {
			if d := filePath(args[2].Ref); d != "" {
				dir = d
			}
		}
		p := path.Join(dir, fmt.Sprintf("%s%d%s", prefix, time.Now().UnixNano(), suffix))
		_ = e.VFS.WriteFile(p, nil)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Ljava/io/File;", "getUsableSpace", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(2 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/io/File;", "getFreeSpace", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(2 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Ljava/io/File;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(filePath(self))), nil
	})

	// Streams (InputStream, ByteArrayInputStream, FileInputStream, BufferedInputStream)
	v.RegisterHostClass("Ljava/io/InputStream;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;")
	v.RegisterHostClass("Ljava/io/ByteArrayInputStream;", "Ljava/io/InputStream;")
	v.RegisterHostClass("Ljava/io/FileInputStream;", "Ljava/io/InputStream;")
	v.RegisterHostClass("Ljava/io/BufferedInputStream;", "Ljava/io/InputStream;")

	getIS := func(o *vm.Object) io.Reader {
		if o == nil {
			return nil
		}
		if s, ok := o.Data.(io.Reader); ok {
			return s
		}
		return nil
	}
	getISOrDex := func(o *vm.Object) io.Reader {
		if r := getIS(o); r != nil {
			return r
		}
		if o != nil && o.Class != nil && !o.Class.IsHost {
			return &dexISReader{vm: v, obj: o}
		}
		return nil
	}
	v.RegisterNative("Ljava/io/InputStream;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		if r == nil {
			return vm.IntVal(-1), nil
		}
		var b [1]byte
		n, err := r.Read(b[:])
		if n == 0 {
			if err != nil && err != io.EOF {
				return vm.IntVal(-1), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(b[0])), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "read", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/NullPointerException;", "read into null byte[]")
		}
		r := getIS(self)
		if r == nil {
			// DEX subclass of InputStream (e.g. Okio RealBufferedSource$1) overrides read([BII)I
			if m := v.LookupVirtual(self.Class, "read", "([BII)I"); m != nil && m.Class.Descriptor != "Ljava/io/InputStream;" {
				return v.ExecMethod(m, self, []vm.Val{args[0], vm.IntVal(0), vm.IntVal(int32(len(arr.Bytes())))})
			}
			if m := v.LookupVirtual(self.Class, "read", "()I"); m != nil && m.Class.Descriptor != "Ljava/io/InputStream;" {
				if len(arr.Bytes()) == 0 {
					return vm.IntVal(0), nil
				}
				val, exc := v.ExecMethod(m, self, nil)
				if exc != nil {
					return vm.IntVal(-1), exc
				}
				c := val.Int()
				if c == -1 {
					return vm.IntVal(-1), nil
				}
				arr.Bytes()[0] = byte(c)
				return vm.IntVal(1), nil
			}
			return vm.IntVal(-1), nil
		}
		if len(arr.Bytes()) == 0 {
			return vm.IntVal(0), nil
		}
		n, err := r.Read(arr.Bytes())
		if n == 0 && err != nil {
			if err != io.EOF {
				return vm.IntVal(-1), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "read", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr == nil || ln < 0 || off < 0 || off+ln > len(arr.Bytes()) {
			return vm.IntVal(-1), nil
		}
		if ln == 0 {
			return vm.IntVal(0), nil
		}
		r := getIS(self)
		if r == nil {
			if m := v.LookupVirtual(self.Class, "read", "()I"); m != nil && m.Class.Descriptor != "Ljava/io/InputStream;" {
				val, exc := v.ExecMethod(m, self, nil)
				if exc != nil {
					return vm.IntVal(-1), exc
				}
				c := val.Int()
				if c == -1 {
					return vm.IntVal(-1), nil
				}
				arr.Bytes()[off] = byte(c)
				i := 1
				for ; i < ln; i++ {
					val2, exc2 := v.ExecMethod(m, self, nil)
					if exc2 != nil {
						break
					}
					c2 := val2.Int()
					if c2 == -1 {
						break
					}
					arr.Bytes()[off+i] = byte(c2)
				}
				return vm.IntVal(int32(i)), nil
			}
			return vm.IntVal(-1), nil
		}
		n, err := r.Read(arr.Bytes()[off : off+ln])
		if n == 0 && err != nil {
			if err != io.EOF {
				return vm.IntVal(-1), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "skip", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		want := args[0].Long()
		if r == nil || want <= 0 {
			return vm.LongVal(0), nil
		}
		n, _ := io.CopyN(io.Discard, r, want)
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c, ok := self.Data.(io.Closer); ok {
			_ = c.Close()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/InputStream;", "available", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := getIS(self)
		for depth := 0; r != nil && depth < 8; depth++ {
			if lr, ok := r.(interface{ Len() int }); ok {
				return vm.IntVal(int32(lr.Len())), nil
			}
			if is, ok := r.(*ioInStream); ok {
				r = is.r
				continue
			}
			if js, ok := r.(*javaSocket); ok && js.virtConn != nil {
				js.virtConn.mu.Lock()
				n := js.virtConn.respBuf.Len()
				js.virtConn.mu.Unlock()
				return vm.IntVal(int32(n)), nil
			}
			break
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b []byte
		if args[0].Ref != nil {
			b = args[0].Ref.Bytes()
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayInputStream;", "<init>", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b []byte
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= len(args[0].Ref.Bytes()) {
				b = args[0].Ref.Bytes()[off : off+ln]
			}
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		if _, ok := e.VFS.ReadFileView(p); !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.SetField("_path", vm.RefVal(v.NewString(p)))
		self.Data = &ioInStream{r: &vfsFileReader{vfs: e.VFS, path: p}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		if _, ok := e.VFS.ReadFileView(p); !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.SetField("_path", vm.RefVal(v.NewString(p)))
		self.Data = &ioInStream{r: &vfsFileReader{vfs: e.VFS, path: p}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "<init>", "(Ljava/io/FileDescriptor;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		self.SetField("_path", vm.RefVal(v.NewString(p)))
		self.Data = &ioInStream{r: &vfsFileReader{vfs: e.VFS, path: p}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "getFD", "()Ljava/io/FileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(self.GetField("_path").Ref)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/FileDescriptor;", p)), nil
	})
	v.RegisterNative("Ljava/io/FileInputStream;", "getChannel", "()Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(self.GetField("_path").Ref)
		b, _ := e.VFS.ReadFileView(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", &rafState{path: p, buf: b})), nil
	})
	v.RegisterNative("Ljava/io/BufferedInputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})

	// FilterInputStream & DataInputStream (big-endian Java DataInput over any host or DEX InputStream)
	v.RegisterHostClass("Ljava/io/FilterInputStream;", "Ljava/io/InputStream;")
	v.RegisterHostClass("Ljava/io/DataInputStream;", "Ljava/io/FilterInputStream;")
	v.RegisterHostClass("Ljava/io/EOFException;", "Ljava/io/IOException;")
	v.RegisterNative("Ljava/io/FilterInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("in", args[0])
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("in", args[0])
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	disReadFull := func(v *vm.VM, self *vm.Object, dst []byte) *vm.Object {
		r := getIS(self)
		if r == nil {
			return v.NewThrowable("Ljava/io/EOFException;", "null input stream")
		}
		got := 0
		for got < len(dst) {
			n, err := r.Read(dst[got:])
			got += n
			if got >= len(dst) {
				break
			}
			if err != nil {
				if err == io.EOF {
					return v.NewThrowable("Ljava/io/EOFException;", "unexpected EOF")
				}
				return v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			if n == 0 {
				return v.NewThrowable("Ljava/io/EOFException;", "unexpected EOF")
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/io/DataInputStream;", "readFully", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null buffer")
		}
		return vm.NullVal(), disReadFull(v, self, args[0].Ref.Bytes())
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readFully", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null buffer")
		}
		if off < 0 || ln < 0 || off+ln > len(arr.Bytes()) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "readFully bounds")
		}
		return vm.NullVal(), disReadFull(v, self, arr.Bytes()[off:off+ln])
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readBoolean", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [1]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.BoolVal(false), exc
		}
		return vm.BoolVal(b[0] != 0), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readByte", "()B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [1]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(int8(b[0]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readUnsignedByte", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [1]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(b[0])), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readShort", "()S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [2]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(int16(uint16(b[0])<<8 | uint16(b[1])))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readUnsignedShort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [2]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(uint16(b[0])<<8 | uint16(b[1]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readChar", "()C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [2]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(uint16(b[0])<<8 | uint16(b[1]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [4]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.IntVal(0), exc
		}
		return vm.IntVal(int32(uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [8]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.LongVal(0), exc
		}
		val := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
			uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
		return vm.LongVal(int64(val)), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readFloat", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [4]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.FloatVal(0), exc
		}
		bits := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
		return vm.FloatVal(math.Float32frombits(bits)), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readDouble", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b [8]byte
		if exc := disReadFull(v, self, b[:]); exc != nil {
			return vm.DoubleVal(0), exc
		}
		bits := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
			uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
		return vm.DoubleVal(math.Float64frombits(bits)), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "readUTF", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var lb [2]byte
		if exc := disReadFull(v, self, lb[:]); exc != nil {
			return vm.NullVal(), exc
		}
		n := int(uint16(lb[0])<<8 | uint16(lb[1]))
		buf := make([]byte, n)
		if exc := disReadFull(v, self, buf); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.NewString(string(buf))), nil
	})
	v.RegisterNative("Ljava/io/DataInputStream;", "skipBytes", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n <= 0 {
			return vm.IntVal(0), nil
		}
		buf := make([]byte, n)
		r := getIS(self)
		if r == nil {
			return vm.IntVal(0), nil
		}
		got := 0
		for got < n {
			k, err := r.Read(buf[got:])
			got += k
			if err != nil || k == 0 {
				break
			}
		}
		return vm.IntVal(int32(got)), nil
	})

	// OutputStream, ByteArrayOutputStream, FileOutputStream, BufferedOutputStream, PrintStream
	type outStream struct {
		path       string
		append     bool
		buf        bytes.Buffer
		flushedLen int
		closed     bool
	}
	v.RegisterHostClass("Ljava/io/OutputStream;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;", "Ljava/io/Flushable;")
	v.RegisterHostClass("Ljava/io/ByteArrayOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/FileOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/BufferedOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/FilterOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/ObjectOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterHostClass("Ljava/io/ObjectInputStream;", "Ljava/io/InputStream;")
	v.RegisterNative("Ljava/io/Closeable;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "<init>", "(Ljava/io/OutputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("out", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "writeObject", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			out := self.GetField("out").Ref
			if out != nil {
				// Write minimal Java serialization stream magic + string/tag bytes so output is non-empty
				payload := []byte{0xac, 0xed, 0x00, 0x05, 0x74}
				s := v.GoString(args[0].Ref)
				if s == "" && args[0].Ref.Class != nil {
					s = args[0].Ref.Class.Descriptor
				}
				if len(s) > 65535 {
					s = s[:65535]
				}
				payload = append(payload, byte(len(s)>>8), byte(len(s)))
				payload = append(payload, []byte(s)...)
				arr := v.NewByteArray(payload)
				_, _ = v.CallVirtual(out, "write", "([B)V", vm.RefVal(arr))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			_, _ = v.CallVirtual(out, "flush", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			_, _ = v.CallVirtual(out, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectOutputStream;", "defaultWriteObject", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("in", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "readObject", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "defaultReadObject", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ObjectInputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if in := self.GetField("in").Ref; in != nil {
			_, _ = v.CallVirtual(in, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/io/DataOutputStream;", "Ljava/io/FilterOutputStream;")
	v.RegisterHostClass("Ljava/io/PrintStream;", "Ljava/io/OutputStream;")

	getOS := func(o *vm.Object) *outStream {
		if o == nil {
			return nil
		}
		if s, ok := o.Data.(*outStream); ok {
			return s
		}
		s := &outStream{}
		o.Data = s
		return s
	}
	flushOS := func(os *outStream) {
		if os == nil || os.path == "" {
			return
		}
		if os.append {
			if os.buf.Len() > 0 {
				_ = e.VFS.AppendFile(os.path, os.buf.Bytes())
				os.buf.Reset()
			}
		} else {
			cur := os.buf.Bytes()
			if os.flushedLen == 0 {
				_ = e.VFS.WriteFile(os.path, cur)
				os.flushedLen = len(cur)
			} else if len(cur) > os.flushedLen {
				_ = e.VFS.AppendFile(os.path, cur[os.flushedLen:])
				os.flushedLen = len(cur)
			}
		}
	}
	v.RegisterNative("Ljava/io/OutputStream;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(io.Writer); ok {
			if _, err := w.Write([]byte{byte(args[0].Int())}); err != nil {
				return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			return vm.NullVal(), nil
		}
		os := getOS(self)
		os.buf.WriteByte(byte(args[0].Int()))
		if os.buf.Len() <= 4096 {
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "write", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(io.Writer); ok {
			if args[0].Ref != nil {
				if _, err := w.Write(args[0].Ref.Bytes()); err != nil {
					return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
				}
			}
			return vm.NullVal(), nil
		}
		if self.Data == nil && args[0].Ref != nil {
			if m := v.LookupVirtual(self.Class, "write", "([BII)V"); m != nil && m.Class.Descriptor != "Ljava/io/OutputStream;" {
				return v.ExecMethod(m, self, []vm.Val{args[0], vm.IntVal(0), vm.IntVal(int32(len(args[0].Ref.Bytes())))})
			}
		}
		os := getOS(self)
		if args[0].Ref != nil {
			os.buf.Write(args[0].Ref.Bytes())
			if os.buf.Len() <= 4096 {
				flushOS(os)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(io.Writer); ok {
			if args[0].Ref != nil {
				off, ln := int(args[1].Int()), int(args[2].Int())
				b := args[0].Ref.Bytes()
				if off >= 0 && ln >= 0 && off+ln <= len(b) {
					if _, err := w.Write(b[off : off+ln]); err != nil {
						return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
					}
				}
			}
			return vm.NullVal(), nil
		}
		if self.Data == nil && args[0].Ref != nil {
			if m := v.LookupVirtual(self.Class, "write", "(I)V"); m != nil && m.Class.Descriptor != "Ljava/io/OutputStream;" {
				off, ln := int(args[1].Int()), int(args[2].Int())
				b := args[0].Ref.Bytes()
				for i := 0; i < ln && off+i < len(b); i++ {
					if _, exc := v.ExecMethod(m, self, []vm.Val{vm.IntVal(int32(b[off+i]))}); exc != nil {
						return vm.NullVal(), exc
					}
				}
				return vm.NullVal(), nil
			}
		}
		os := getOS(self)
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && ln >= 0 && off+ln <= len(b) {
				os.buf.Write(b[off : off+ln])
				if os.buf.Len() <= 4096 {
					flushOS(os)
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if fl, ok := self.Data.(interface{ Flush() error }); ok {
			_ = fl.Flush()
			return vm.NullVal(), nil
		}
		if _, ok := self.Data.(io.Writer); ok {
			return vm.NullVal(), nil
		}
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cl, ok := self.Data.(io.Closer); ok {
			_ = cl.Close()
			return vm.NullVal(), nil
		}
		if _, ok := self.Data.(io.Writer); ok {
			return vm.NullVal(), nil
		}
		os := getOS(self)
		flushOS(os)
		if os != nil && os.path != "" {
			e.VFS.UnregisterSyncer(os.path)
		}
		os.closed = true
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &outStream{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "toByteArray", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray(getOS(self).buf.Bytes())), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "toString", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getOS(self).buf.String())), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getOS(self).buf.Len())), nil
	})
	v.RegisterNative("Ljava/io/ByteArrayOutputStream;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getOS(self).buf.Reset()
		return vm.NullVal(), nil
	})
	// FilterOutputStream & DataOutputStream (big-endian DataOutput over any OutputStream)
	dosWrite := func(v *vm.VM, self *vm.Object, data []byte) *vm.Object {
		out := self.GetField("out").Ref
		if out == nil {
			return nil
		}
		if w, ok := out.Data.(io.Writer); ok {
			if _, err := w.Write(data); err != nil {
				return v.NewThrowable("Ljava/io/IOException;", err.Error())
			}
			self.SetField("written", vm.IntVal(self.GetField("written").Int()+int32(len(data))))
			return nil
		}
		arr := v.NewByteArray(data)
		_, exc := v.CallVirtual(out, "write", "([B)V", vm.RefVal(arr))
		if exc == nil {
			self.SetField("written", vm.IntVal(self.GetField("written").Int()+int32(len(data))))
		}
		return exc
	}
	v.RegisterNative("Ljava/io/FilterOutputStream;", "<init>", "(Ljava/io/OutputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("out", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "<init>", "(Ljava/io/OutputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("out", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), dosWrite(v, self, []byte{byte(args[0].Int())})
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "write", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		return vm.NullVal(), dosWrite(v, self, args[0].Ref.Bytes())
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		b := args[0].Ref.Bytes()
		if off < 0 || ln < 0 || off+ln > len(b) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "write bounds")
		}
		return vm.NullVal(), dosWrite(v, self, b[off:off+ln])
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			return v.CallVirtual(out, "flush", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FilterOutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if out := self.GetField("out").Ref; out != nil {
			return v.CallVirtual(out, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeBoolean", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var b byte
		if args[0].Bool() {
			b = 1
		}
		return vm.NullVal(), dosWrite(v, self, []byte{b})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeByte", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), dosWrite(v, self, []byte{byte(args[0].Int())})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeShort", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint16(args[0].Int())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeChar", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint16(args[0].Int())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeInt", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint32(args[0].Int())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeLong", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := uint64(args[0].Long())
		return vm.NullVal(), dosWrite(v, self, []byte{
			byte(val >> 56), byte(val >> 48), byte(val >> 40), byte(val >> 32),
			byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val),
		})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeFloat", "(F)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := math.Float32bits(args[0].Float())
		return vm.NullVal(), dosWrite(v, self, []byte{byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val)})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeDouble", "(D)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := math.Float64bits(args[0].Double())
		return vm.NullVal(), dosWrite(v, self, []byte{
			byte(val >> 56), byte(val >> 48), byte(val >> 40), byte(val >> 32),
			byte(val >> 24), byte(val >> 16), byte(val >> 8), byte(val),
		})
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeBytes", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), dosWrite(v, self, []byte(v.GoString(args[0].Ref)))
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "writeUTF", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := []byte(v.GoString(args[0].Ref))
		buf := make([]byte, 2+len(s))
		buf[0] = byte(len(s) >> 8)
		buf[1] = byte(len(s))
		copy(buf[2:], s)
		return vm.NullVal(), dosWrite(v, self, buf)
	})
	v.RegisterNative("Ljava/io/DataOutputStream;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("written"), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		_ = e.VFS.WriteFile(p, nil)
		os := &outStream{path: p}
		self.Data = os
		e.VFS.RegisterSyncer(p, func() { flushOS(os) })
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/io/File;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		ap := args[1].Bool()
		if !ap {
			_ = e.VFS.WriteFile(p, nil)
		}
		os := &outStream{path: p, append: ap}
		self.Data = os
		e.VFS.RegisterSyncer(p, func() { flushOS(os) })
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		_ = e.VFS.WriteFile(p, nil)
		os := &outStream{path: p}
		self.Data = os
		e.VFS.RegisterSyncer(p, func() { flushOS(os) })
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		ap := args[1].Bool()
		if !ap {
			_ = e.VFS.WriteFile(p, nil)
		}
		os := &outStream{path: p, append: ap}
		self.Data = os
		e.VFS.RegisterSyncer(p, func() { flushOS(os) })
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "<init>", "(Ljava/io/FileDescriptor;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fd := args[0].Ref
		if fd == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "FileDescriptor is null")
		}
		if rafObj := fd.GetField("_rafOwner").Ref; rafObj != nil {
			if r, ok := rafObj.Data.(*rafState); ok && r != nil {
				self.Data = &rafOutWriter{r: r, e: e}
				self.SetField("_rafOwner", vm.RefVal(rafObj))
				return vm.NullVal(), nil
			}
		}
		if outObj := fd.GetField("_outStream").Ref; outObj != nil {
			if w, ok := outObj.Data.(io.Writer); ok && w != nil {
				self.Data = w
				return vm.NullVal(), nil
			}
			if os, ok := outObj.Data.(*outStream); ok && os != nil {
				self.Data = os
				return vm.NullVal(), nil
			}
		}
		if p, ok := fd.Data.(string); ok && p != "" {
			os := &outStream{path: p}
			self.Data = os
			e.VFS.RegisterSyncer(p, func() { flushOS(os) })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "getFD", "()Ljava/io/FileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		fd := v.NewObjectWithData("Ljava/io/FileDescriptor;", p)
		if w, ok := self.Data.(*rafOutWriter); ok && w != nil && w.r != nil {
			fd.Data = w.r.path
			if rafObj := self.GetField("_rafOwner").Ref; rafObj != nil {
				fd.SetField("_rafOwner", vm.RefVal(rafObj))
			}
			fd.SetField("_outStream", vm.RefVal(self))
		} else if os, ok := self.Data.(*outStream); ok && os != nil {
			fd.Data = os.path
			fd.SetField("_outStream", vm.RefVal(self))
		}
		return vm.RefVal(fd), nil
	})
	v.RegisterNative("Ljava/io/FileOutputStream;", "getChannel", "()Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w, ok := self.Data.(*rafOutWriter); ok && w != nil && w.r != nil {
			return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", w.r)), nil
		}
		p := ""
		var b []byte
		if os, ok := self.Data.(*outStream); ok && os != nil {
			p = os.path
			b, _ = e.VFS.ReadFile(p)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", &rafState{path: p, buf: b})), nil
	})
	v.RegisterHostClass("Ljava/io/FileDescriptor;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/io/FileDescriptor;", "sync", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ref := self.GetField("_rafOwner").Ref; ref != nil {
			if r, ok := ref.Data.(*rafState); ok && r != nil {
				r.syncToVFS(e)
			}
		}
		if ref := self.GetField("_outStream").Ref; ref != nil {
			if fl, ok := ref.Data.(interface{ Flush() error }); ok {
				_ = fl.Flush()
			} else if os, ok := ref.Data.(*outStream); ok && os != nil {
				flushOS(os)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileDescriptor;", "valid", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.BoolVal(s != ""), nil
	})
	v.RegisterNative("Ljava/io/BufferedOutputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if w, ok := args[0].Ref.Data.(io.Writer); ok {
				self.Data = w
			} else {
				self.Data = getOS(args[0].Ref)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintStream;", "println", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			v.Log("[stdout] %s", v.GoString(args[0].Ref))
		}
		return vm.NullVal(), nil
	})

	// Readers & Writers
	v.RegisterHostClass("Ljava/io/Reader;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;")
	v.RegisterHostClass("Ljava/io/StringReader;", "Ljava/io/Reader;")
	v.RegisterHostClass("Ljava/io/InputStreamReader;", "Ljava/io/Reader;")
	v.RegisterHostClass("Ljava/io/FileReader;", "Ljava/io/InputStreamReader;")
	v.RegisterHostClass("Ljava/io/BufferedReader;", "Ljava/io/Reader;")

	v.RegisterNative("Ljava/io/StringReader;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &ioInStream{r: strings.NewReader(v.GoString(args[0].Ref))}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/InputStreamReader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = &ioInStream{r: getISOrDex(args[0].Ref)}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileReader;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, ok := e.VFS.ReadFileView(filePath(args[0].Ref))
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", filePath(args[0].Ref))
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileReader;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(args[0].Ref)
		b, ok := e.VFS.ReadFileView(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		self.Data = &ioInStream{r: bytes.NewReader(b)}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedReader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			r := getISOrDex(args[0].Ref)
			if r != nil {
				self.Data = bufio.NewReader(r)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedReader;", "readLine", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		br, ok := self.Data.(*bufio.Reader)
		if !ok || br == nil {
			return vm.NullVal(), nil
		}
		line, err := br.ReadString('\n')
		if err != nil && len(line) == 0 {
			return vm.NullVal(), nil
		}
		line = strings.TrimRight(line, "\r\n")
		return vm.RefVal(v.NewString(line)), nil
	})
	v.RegisterNative("Ljava/io/BufferedReader;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		br, ok := self.Data.(*bufio.Reader)
		if !ok || br == nil {
			return vm.IntVal(-1), nil
		}
		r, _, err := br.ReadRune()
		if err != nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(r)), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if br, ok := self.Data.(*bufio.Reader); ok && br != nil {
			r, _, err := br.ReadRune()
			if err != nil {
				return vm.IntVal(-1), nil
			}
			return vm.IntVal(int32(r)), nil
		}
		r := getIS(self)
		if r == nil {
			return vm.IntVal(-1), nil
		}
		var b [1]byte
		n, err := r.Read(b[:])
		if n == 0 && err != nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(b[0])), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "([CII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var r io.Reader
		if br, ok := self.Data.(*bufio.Reader); ok && br != nil {
			r = br
		} else {
			r = getIS(self)
		}
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if r == nil || arr == nil || ln <= 0 {
			return vm.IntVal(-1), nil
		}
		if off+ln > len(arr.Ints()) {
			ln = len(arr.Ints()) - off
		}
		if ln <= 0 {
			return vm.IntVal(0), nil
		}
		buf := make([]byte, ln)
		n, err := r.Read(buf)
		if n == 0 && err != nil {
			return vm.IntVal(-1), nil
		}
		runes := []rune(string(buf[:n]))
		if len(runes) > ln {
			runes = runes[:ln]
		}
		for i, ch := range runes {
			arr.Ints()[off+i] = int64(ch)
		}
		return vm.IntVal(int32(len(runes))), nil
	})
	v.RegisterNative("Ljava/io/Reader;", "read", "([C)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.IntVal(-1), nil
		}
		return v.CallVirtual(self, "read", "([CII)I", args[0], vm.IntVal(0), vm.IntVal(int32(len(arr.Ints()))))
	})
	v.RegisterNative("Ljava/io/Reader;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// java.io.Writer / FileWriter / BufferedWriter / StringWriter / PrintWriter
	v.RegisterHostClass("Ljava/io/Writer;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;", "Ljava/io/Flushable;")
	v.RegisterHostClass("Ljava/io/FileWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/OutputStreamWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/BufferedWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/StringWriter;", "Ljava/io/Writer;")
	v.RegisterHostClass("Ljava/io/PrintWriter;", "Ljava/io/Writer;")

	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/io/File;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &outStream{path: filePath(args[0].Ref), append: args[1].Bool()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		_ = e.VFS.WriteFile(p, nil)
		self.Data = &outStream{path: p}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		_ = e.VFS.WriteFile(p, nil)
		self.Data = &outStream{path: p}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/FileWriter;", "<init>", "(Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		self.Data = &outStream{path: p, append: args[1].Bool()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/OutputStreamWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/BufferedWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/StringWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &outStream{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/StringWriter;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getOS(self).buf.String())), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.Data = getOS(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "print", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "print", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			res, exc := v.CallVirtual(args[0].Ref, "toString", "()Ljava/lang/String;")
			if exc == nil {
				os.buf.WriteString(v.GoString(res.Ref))
			}
		} else {
			os.buf.WriteString("null")
		}
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "println", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteByte('\n')
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "println", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		os.buf.WriteByte('\n')
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "println", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			res, exc := v.CallVirtual(args[0].Ref, "toString", "()Ljava/lang/String;")
			if exc == nil {
				os.buf.WriteString(v.GoString(res.Ref))
			}
		} else {
			os.buf.WriteString("null")
		}
		os.buf.WriteByte('\n')
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/PrintWriter;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteRune(rune(args[0].Int()))
		flushOS(os)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "([CII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			for i := off; i < off+ln && i < len(args[0].Ref.Ints()); i++ {
				os.buf.WriteRune(rune(args[0].Ref.Ints()[i]))
			}
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "([C)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		if args[0].Ref != nil {
			for _, c := range args[0].Ref.Ints() {
				os.buf.WriteRune(rune(c))
			}
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "(Ljava/lang/String;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		s := v.GoString(args[0].Ref)
		off, ln := int(args[1].Int()), int(args[2].Int())
		if off >= 0 && off+ln <= len(s) {
			os.buf.WriteString(s[off : off+ln])
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "append", "(Ljava/lang/CharSequence;)Ljava/io/Writer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteString(v.GoString(args[0].Ref))
		flushOS(os)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "append", "(C)Ljava/io/Writer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		os.buf.WriteRune(rune(args[0].Int()))
		flushOS(os)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "write", "([CII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		os := getOS(self)
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if arr != nil && ln > 0 && off >= 0 && off < len(arr.Ints()) {
			end := off + ln
			if end > len(arr.Ints()) {
				end = len(arr.Ints())
			}
			runes := make([]rune, end-off)
			for i := off; i < end; i++ {
				runes[i-off] = rune(arr.Ints()[i])
			}
			os.buf.WriteString(string(runes))
			flushOS(os)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/Writer;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		flushOS(getOS(self))
		return vm.NullVal(), nil
	})

	// java.time.LocalDate (standard JDK 8+ date API)
	v.RegisterHostClass("Ljava/time/LocalDate;", "Ljava/lang/Object;")
	newLocalDate := func(t time.Time) *vm.Object {
		return v.NewObjectWithData("Ljava/time/LocalDate;", t)
	}
	getLD := func(o *vm.Object) time.Time {
		if o != nil {
			if t, ok := o.Data.(time.Time); ok {
				return t
			}
		}
		return time.Now()
	}
	v.RegisterNative("Ljava/time/LocalDate;", "now", "()Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newLocalDate(time.Now())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "of", "(III)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		t := time.Date(int(args[0].Int()), time.Month(args[1].Int()), int(args[2].Int()), 0, 0, 0, 0, time.UTC)
		return vm.RefVal(newLocalDate(t)), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "parse", "(Ljava/lang/CharSequence;)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		t, err := time.Parse("2006-01-02", v.GoString(args[0].Ref))
		if err != nil {
			t = time.Now()
		}
		return vm.RefVal(newLocalDate(t)), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getLD(self).Format("2006-01-02"))), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "getYear", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getLD(self).Year())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "getMonthValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getLD(self).Month())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "getDayOfMonth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getLD(self).Day())), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "minusDays", "(J)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newLocalDate(getLD(self).AddDate(0, 0, -int(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/time/LocalDate;", "plusDays", "(J)Ljava/time/LocalDate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newLocalDate(getLD(self).AddDate(0, 0, int(args[0].Long())))), nil
	})

	// java.io.RandomAccessFile (backed by shared *rafState for FileChannel & FileDescriptor)
	v.RegisterHostClass("Ljava/io/RandomAccessFile;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/io/AutoCloseable;", "Ljava/io/DataInput;", "Ljava/io/DataOutput;")
	v.RegisterNative("Ljava/io/RandomAccessFile;", "<init>", "(Ljava/io/File;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := filePath(args[0].Ref)
		mode := ""
		if len(args) > 1 {
			mode = v.GoString(args[1].Ref)
		}
		var b []byte
		if strings.Contains(mode, "w") {
			b, _ = e.VFS.ReadFile(p)
		} else {
			b, _ = e.VFS.ReadFileView(p)
		}
		e.NoteOpenedMediaFile(p, b)
		r := &rafState{path: p, buf: b}
		self.Data = r
		if strings.Contains(mode, "w") {
			e.VFS.RegisterSyncer(p, func() { r.syncToVFS(e) })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.Norm(v.GoString(args[0].Ref))
		mode := ""
		if len(args) > 1 {
			mode = v.GoString(args[1].Ref)
		}
		var b []byte
		if strings.Contains(mode, "w") {
			b, _ = e.VFS.ReadFile(p)
		} else {
			b, _ = e.VFS.ReadFileView(p)
		}
		e.NoteOpenedMediaFile(p, b)
		r := &rafState{path: p, buf: b}
		self.Data = r
		if strings.Contains(mode, "w") {
			e.VFS.RegisterSyncer(p, func() { r.syncToVFS(e) })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "seek", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			r.pos = args[0].Long()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "getFilePointer", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			return vm.LongVal(r.pos), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "getFD", "()Ljava/io/FileDescriptor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if r, ok := self.Data.(*rafState); ok && r != nil {
			p = r.path
		}
		fd := v.NewObjectWithData("Ljava/io/FileDescriptor;", p)
		fd.SetField("_rafOwner", vm.RefVal(self))
		return vm.RefVal(fd), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "getChannel", "()Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*rafState)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel;", r)), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "read", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos < int64(len(r.buf)) {
			b := r.buf[r.pos]
			r.pos++
			return vm.IntVal(int32(b)), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "read", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			if r.pos >= int64(len(r.buf)) {
				return vm.IntVal(-1), nil
			}
			n := copy(args[0].Ref.Bytes(), r.buf[r.pos:])
			r.pos += int64(n)
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "read", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			if r.pos >= int64(len(r.buf)) {
				return vm.IntVal(-1), nil
			}
			off, ln := int(args[1].Int()), int(args[2].Int())
			n := copy(args[0].Ref.Bytes()[off:off+ln], r.buf[r.pos:])
			r.pos += int64(n)
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readFully", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			dst := args[0].Ref.Bytes()
			if int(r.pos)+len(dst) > len(r.buf) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/EOFException;", "readFully EOF")
			}
			n := copy(dst, r.buf[r.pos:])
			r.pos += int64(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readFully", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off < 0 || ln < 0 || off+ln > len(args[0].Ref.Bytes()) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "readFully bounds")
			}
			if int(r.pos)+ln > len(r.buf) {
				return vm.NullVal(), v.NewThrowable("Ljava/io/EOFException;", "readFully EOF")
			}
			n := copy(args[0].Ref.Bytes()[off:off+ln], r.buf[r.pos:int(r.pos)+ln])
			r.pos += int64(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readByte", "()B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos < int64(len(r.buf)) {
			b := int8(r.buf[r.pos])
			r.pos++
			return vm.IntVal(int32(b)), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readByte EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readUnsignedByte", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos < int64(len(r.buf)) {
			b := int32(r.buf[r.pos])
			r.pos++
			return vm.IntVal(b), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readUnsignedByte EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readShort", "()S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+2 <= int64(len(r.buf)) {
			val := int16(uint16(r.buf[r.pos])<<8 | uint16(r.buf[r.pos+1]))
			r.pos += 2
			return vm.IntVal(int32(val)), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readShort EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readUnsignedShort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+2 <= int64(len(r.buf)) {
			val := int32(uint16(r.buf[r.pos])<<8 | uint16(r.buf[r.pos+1]))
			r.pos += 2
			return vm.IntVal(val), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readUnsignedShort EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+4 <= int64(len(r.buf)) {
			val := int32(uint32(r.buf[r.pos])<<24 | uint32(r.buf[r.pos+1])<<16 | uint32(r.buf[r.pos+2])<<8 | uint32(r.buf[r.pos+3]))
			r.pos += 4
			return vm.IntVal(val), nil
		}
		return vm.IntVal(0), v.NewThrowable("Ljava/io/EOFException;", "readInt EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "readLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r.pos+8 <= int64(len(r.buf)) {
			var u uint64
			for i := int64(0); i < 8; i++ {
				u = (u << 8) | uint64(r.buf[r.pos+i])
			}
			r.pos += 8
			return vm.LongVal(int64(u)), nil
		}
		return vm.LongVal(0), v.NewThrowable("Ljava/io/EOFException;", "readLong EOF")
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "writeInt", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			x := uint32(args[0].Int())
			b := [4]byte{byte(x >> 24), byte(x >> 16), byte(x >> 8), byte(x)}
			r.writeAt(e, r.pos, b[:])
			r.pos += 4
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "writeLong", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			x := uint64(args[0].Long())
			b := [8]byte{byte(x >> 56), byte(x >> 48), byte(x >> 40), byte(x >> 32), byte(x >> 24), byte(x >> 16), byte(x >> 8), byte(x)}
			r.writeAt(e, r.pos, b[:])
			r.pos += 8
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "skipBytes", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			n := int64(args[0].Int())
			if n <= 0 {
				return vm.IntVal(0), nil
			}
			rem := int64(len(r.buf)) - r.pos
			if n > rem {
				n = rem
			}
			if n < 0 {
				n = 0
			}
			r.pos += n
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/Collections;", "reverse", "(Ljava/util/List;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if l, ok := args[0].Ref.Data.(*javaList); ok && l != nil {
				l.mu.Lock()
				for i, j := 0, len(l.items)-1; i < j; i, j = i+1, j-1 {
					l.items[i], l.items[j] = l.items[j], l.items[i]
				}
				l.mu.Unlock()
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Collection;", "removeIf", "(Ljava/util/function/Predicate;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pred := args[0].Ref
		if pred == nil {
			return vm.BoolVal(false), nil
		}
		if l, ok := self.Data.(*javaList); ok && l != nil {
			l.mu.Lock()
			items := append([]*vm.Object(nil), l.items...)
			l.mu.Unlock()
			var kept []*vm.Object
			removed := false
			for _, it := range items {
				r, exc := v.CallVirtual(pred, "test", "(Ljava/lang/Object;)Z", vm.RefVal(it))
				if exc == nil && r.Bool() {
					removed = true
				} else {
					kept = append(kept, it)
				}
			}
			l.mu.Lock()
			l.items = kept
			l.mu.Unlock()
			return vm.BoolVal(removed), nil
		}
		return vm.BoolVal(false), nil
	})
	// java.util.Stack
	stackList := func(self *vm.Object) *javaList {
		l, ok := self.Data.(*javaList)
		if !ok || l == nil {
			l = &javaList{}
			self.Data = l
		}
		return l
	}
	v.RegisterNative("Ljava/util/Stack;", "push", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.Lock()
		l.items = append(l.items, args[0].Ref)
		l.mu.Unlock()
		return args[0], nil
	})
	v.RegisterNative("Ljava/util/Stack;", "pop", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.Lock()
		defer l.mu.Unlock()
		if len(l.items) == 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/util/EmptyStackException;", "empty stack")
		}
		top := l.items[len(l.items)-1]
		l.items = l.items[:len(l.items)-1]
		return vm.RefVal(top), nil
	})
	v.RegisterNative("Ljava/util/Stack;", "peek", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.RLock()
		defer l.mu.RUnlock()
		if len(l.items) == 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/util/EmptyStackException;", "empty stack")
		}
		return vm.RefVal(l.items[len(l.items)-1]), nil
	})
	v.RegisterNative("Ljava/util/Stack;", "empty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := stackList(self)
		l.mu.RLock()
		empty := len(l.items) == 0
		l.mu.RUnlock()
		return vm.BoolVal(empty), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			b := [1]byte{byte(args[0].Int())}
			r.writeAt(e, r.pos, b[:])
			r.pos++
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "write", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			src := args[0].Ref.Bytes()
			r.writeAt(e, r.pos, src)
			r.pos += int64(len(src))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			src := args[0].Ref.Bytes()[off : off+ln]
			r.writeAt(e, r.pos, src)
			r.pos += int64(ln)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "setLength", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			ln := int(args[0].Long())
			if ln < 0 {
				ln = 0
			}
			if ln < len(r.buf) {
				r.buf = r.buf[:ln]
			} else if ln > len(r.buf) {
				r.buf = append(r.buf, make([]byte, ln-len(r.buf))...)
			}
			r.dirty = true
			r.syncToVFS(e)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "length", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			return vm.LongVal(int64(len(r.buf))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/io/RandomAccessFile;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok {
			r.syncToVFS(e)
			e.VFS.UnregisterSyncer(r.path)
		}
		return vm.NullVal(), nil
	})

	// java.nio.charset.* & java.nio.file.*
	v.RegisterHostClass("Ljava/nio/charset/Charset;", "Ljava/lang/Object;")
	utf8CS := v.NewObjectWithData("Ljava/nio/charset/Charset;", "UTF-8")
	v.RegisterNative("Ljava/nio/charset/Charset;", "forName", "(Ljava/lang/String;)Ljava/nio/charset/Charset;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(utf8CS), nil
	})
	v.RegisterNative("Ljava/nio/charset/Charset;", "defaultCharset", "()Ljava/nio/charset/Charset;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(utf8CS), nil
	})
	v.RegisterNative("Ljava/nio/charset/Charset;", "name", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if s, ok := self.Data.(string); ok && s != "" {
			return vm.RefVal(v.NewString(s)), nil
		}
		return vm.RefVal(v.NewString("UTF-8")), nil
	})
	v.RegisterNative("Ljava/nio/charset/Charset;", "displayName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if s, ok := self.Data.(string); ok && s != "" {
			return vm.RefVal(v.NewString(s)), nil
		}
		return vm.RefVal(v.NewString("UTF-8")), nil
	})
	v.RegisterNative("Ljava/nio/charset/Charset;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if s, ok := self.Data.(string); ok && s != "" {
			return vm.RefVal(v.NewString(s)), nil
		}
		return vm.RefVal(v.NewString("UTF-8")), nil
	})
	v.RegisterHostClass("Ljava/nio/charset/StandardCharsets;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/nio/charset/StandardCharsets;", "UTF_8", "Ljava/nio/charset/Charset;", vm.RefVal(utf8CS))
	v.RegisterStaticField("Ljava/nio/charset/StandardCharsets;", "US_ASCII", "Ljava/nio/charset/Charset;", vm.RefVal(utf8CS))
	v.RegisterStaticField("Ljava/nio/charset/StandardCharsets;", "ISO_8859_1", "Ljava/nio/charset/Charset;", vm.RefVal(utf8CS))

	v.RegisterHostClass("Ljava/nio/file/Paths;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/Path;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/Files;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/FileSystemException;", "Ljava/io/IOException;")
	v.RegisterHostClass("Ljava/nio/file/NoSuchFileException;", "Ljava/nio/file/FileSystemException;")
	v.RegisterHostClass("Ljava/nio/file/LinkOption;", "Ljava/lang/Enum;")
	noFollow := v.NewObject("Ljava/nio/file/LinkOption;")
	noFollow.SetField("name", vm.RefVal(v.NewString("NOFOLLOW_LINKS")))
	noFollow.SetField("ordinal", vm.IntVal(0))
	v.RegisterStaticField("Ljava/nio/file/LinkOption;", "NOFOLLOW_LINKS", "Ljava/nio/file/LinkOption;", vm.RefVal(noFollow))
	v.RegisterHostClass("Ljava/nio/file/attribute/UserPrincipal;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/attribute/GroupPrincipal;", "Ljava/nio/file/attribute/UserPrincipal;")
	v.RegisterHostClass("Ljava/nio/file/attribute/FileTime;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/attribute/BasicFileAttributes;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/file/attribute/PosixFileAttributes;", "Ljava/nio/file/attribute/BasicFileAttributes;")
	nioStatMeta := func(p string) (devMaj, devMin, uid, gid uint32, ino uint64, ownerName string) {
		cp := path.Clean(p)
		switch {
		case cp == "/sys" || strings.HasPrefix(cp, "/sys/"):
			devMaj, devMin, uid, gid, ownerName = 0, 20, 0, 0, "root"
		case cp == "/proc" || strings.HasPrefix(cp, "/proc/"):
			devMaj, devMin, uid, gid, ownerName = 0, 4, 0, 0, "root"
		case cp == "/dev" || strings.HasPrefix(cp, "/dev/"):
			devMaj, devMin, uid, gid, ownerName = 0, 5, 0, 0, "root"
		case cp == "/system" || strings.HasPrefix(cp, "/system/") || cp == "/etc" || strings.HasPrefix(cp, "/etc/") || cp == "/system_ext" || strings.HasPrefix(cp, "/system_ext/") || cp == "/product" || strings.HasPrefix(cp, "/product/") || cp == "/apex" || strings.HasPrefix(cp, "/apex/") || cp == "/bin" || cp == "/sbin" || cp == "/":
			devMaj, devMin, uid, gid, ownerName = 253, 0, 0, 0, "root"
		case cp == "/vendor" || strings.HasPrefix(cp, "/vendor/") || cp == "/odm" || strings.HasPrefix(cp, "/odm/"):
			devMaj, devMin, uid, gid, ownerName = 253, 1, 0, 0, "root"
		case cp == "/storage" || strings.HasPrefix(cp, "/storage/") || cp == "/sdcard" || strings.HasPrefix(cp, "/sdcard/"):
			devMaj, devMin, uid, gid, ownerName = 0, 65, 0, 1028, "root"
		case cp == "/data" || cp == "/data/data" || cp == "/data/user" || cp == "/data/user/0" || cp == "/data/app" || strings.HasPrefix(cp, "/data/app/") || cp == "/data/local" || cp == "/data/local/tmp":
			devMaj, devMin, uid, gid, ownerName = 253, 2, 1000, 1000, "system"
		default:
			devMaj, devMin, uid, gid, ownerName = 253, 2, 10214, 10214, "u0_a214"
		}
		switch cp {
		case "/sys", "/proc":
			ino = 1 // Linux KERNFS_ROOT_INO / PROC_ROOT_INO
		case "/":
			ino = 2 // Linux EXT4_ROOT_INO
		default:
			var h uint64 = 14695981039346656037
			for i := 0; i < len(cp); i++ {
				h ^= uint64(cp[i])
				h *= 1099511628211
			}
			ino = (h & 0x7fffffff) | 4
		}
		return
	}
	v.RegisterNative("Ljava/nio/file/Paths;", "get", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/nio/file/Path;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := v.GoString(args[0].Ref)
		if len(args) > 1 && args[1].Ref != nil {
			for _, seg := range args[1].Ref.Refs() {
				if seg != nil {
					base = path.Join(base, v.GoString(seg))
				}
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/Path;", base)), nil
	})
	v.RegisterNative("Ljava/nio/file/Path;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		return vm.RefVal(v.NewString(p)), nil
	})
	v.RegisterNative("Ljava/nio/file/Path;", "toFile", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/UserPrincipal;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		return vm.RefVal(v.NewString(name)), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/FileTime;", "toMillis", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		return vm.LongVal(ms), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/FileTime;", "to", "(Ljava/util/concurrent/TimeUnit;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(int64)
		if args[0].Ref != nil {
			if u, ok := args[0].Ref.Data.(string); ok {
				switch u {
				case "NANOSECONDS":
					return vm.LongVal(ms * 1_000_000), nil
				case "MICROSECONDS":
					return vm.LongVal(ms * 1_000), nil
				case "SECONDS":
					return vm.LongVal(ms / 1_000), nil
				case "MINUTES":
					return vm.LongVal(ms / 60_000), nil
				case "HOURS":
					return vm.LongVal(ms / 3_600_000), nil
				case "DAYS":
					return vm.LongVal(ms / 86_400_000), nil
				}
			}
		}
		return vm.LongVal(ms), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "exists", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		p, _ := args[0].Ref.Data.(string)
		ex, _ := e.VFS.Exists(p)
		return vm.BoolVal(ex), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "isDirectory", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		p, _ := args[0].Ref.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "isRegularFile", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		p, _ := args[0].Ref.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && !isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "isSymbolicLink", "(Ljava/nio/file/Path;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "getOwner", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Ljava/nio/file/attribute/UserPrincipal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		_, _, _, _, _, owner := nioStatMeta(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "getAttribute", "(Ljava/nio/file/Path;Ljava/lang/String;[Ljava/nio/file/LinkOption;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		attr := v.GoString(args[1].Ref)
		devMaj, devMin, uid, gid, ino, owner := nioStatMeta(p)
		stDev := (uint64(devMaj) << 8) | uint64(devMin)
		switch attr {
		case "fileKey", "basic:fileKey", "unix:fileKey":
			return vm.RefVal(v.NewString(fmt.Sprintf("(dev=%x,ino=%d)", stDev, ino))), nil
		case "unix:ino", "ino":
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(int64(ino)))
			return vm.RefVal(o), nil
		case "unix:uid", "uid":
			o := v.NewObject("Ljava/lang/Integer;")
			o.SetField("value", vm.IntVal(int32(uid)))
			return vm.RefVal(o), nil
		case "unix:gid", "gid":
			o := v.NewObject("Ljava/lang/Integer;")
			o.SetField("value", vm.IntVal(int32(gid)))
			return vm.RefVal(o), nil
		case "unix:dev", "dev":
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(int64(stDev)))
			return vm.RefVal(o), nil
		case "unix:owner", "owner", "posix:owner":
			return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)), nil
		default:
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(int64(ino)))
			return vm.RefVal(o), nil
		}
	})
	v.RegisterNative("Ljava/nio/file/Files;", "readAttributes", "(Ljava/nio/file/Path;Ljava/lang/Class;[Ljava/nio/file/LinkOption;)Ljava/nio/file/attribute/BasicFileAttributes;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/PosixFileAttributes;", p)), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "readAttributes", "(Ljava/nio/file/Path;Ljava/lang/String;[Ljava/nio/file/LinkOption;)Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		if ex, _ := e.VFS.Exists(p); !ex {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/file/NoSuchFileException;", p)
		}
		devMaj, devMin, uid, gid, ino, owner := nioStatMeta(p)
		stDev := (uint64(devMaj) << 8) | uint64(devMin)
		m := v.NewObject("Ljava/util/HashMap;")
		_, _ = v.CallVirtual(m, "<init>", "()V")
		putLong := func(k string, val int64) {
			o := v.NewObject("Ljava/lang/Long;")
			o.SetField("value", vm.LongVal(val))
			_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString(k)), vm.RefVal(o))
		}
		putInt := func(k string, val int32) {
			o := v.NewObject("Ljava/lang/Integer;")
			o.SetField("value", vm.IntVal(val))
			_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString(k)), vm.RefVal(o))
		}
		putLong("ino", int64(ino))
		putLong("dev", int64(stDev))
		putInt("uid", int32(uid))
		putInt("gid", int32(gid))
		putInt("mode", 0040755)
		putLong("size", 4096)
		_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("fileKey")), vm.RefVal(v.NewString(fmt.Sprintf("(dev=%x,ino=%d)", stDev, ino))))
		_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("owner")), vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)))
		return vm.RefVal(m), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "fileKey", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		devMaj, devMin, _, _, ino, _ := nioStatMeta(p)
		stDev := (uint64(devMaj) << 8) | uint64(devMin)
		return vm.RefVal(v.NewString(fmt.Sprintf("(dev=%x,ino=%d)", stDev, ino))), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "isDirectory", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "isRegularFile", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		ex, isDir := e.VFS.Exists(p)
		return vm.BoolVal(ex && !isDir), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "isSymbolicLink", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", "size", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		if b, ok := e.VFS.ReadFileView(p); ok {
			return vm.LongVal(int64(len(b))), nil
		}
		return vm.LongVal(4096), nil
	})
	for _, tm := range []string{"creationTime", "lastModifiedTime", "lastAccessTime"} {
		v.RegisterNative("Ljava/nio/file/attribute/BasicFileAttributes;", tm, "()Ljava/nio/file/attribute/FileTime;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/FileTime;", time.Now().UnixMilli()-43200_000)), nil
		})
	}
	v.RegisterNative("Ljava/nio/file/attribute/PosixFileAttributes;", "owner", "()Ljava/nio/file/attribute/UserPrincipal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		_, _, _, _, _, owner := nioStatMeta(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/UserPrincipal;", owner)), nil
	})
	v.RegisterNative("Ljava/nio/file/attribute/PosixFileAttributes;", "group", "()Ljava/nio/file/attribute/GroupPrincipal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := self.Data.(string)
		_, _, _, _, _, owner := nioStatMeta(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/file/attribute/GroupPrincipal;", owner)), nil
	})
	v.RegisterNative("Ljava/nio/file/Files;", "readAllBytes", "(Ljava/nio/file/Path;)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p, _ := args[0].Ref.Data.(string)
		b, ok := e.VFS.ReadFile(p)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "not found: "+p)
		}
		return vm.RefVal(v.NewByteArray(b)), nil
	})
}
