package harmony

import (
	"bytes"
	"path"
	"strings"
)

var arkFileModes = map[string]int{
	"READ_ONLY": 0, "WRITE_ONLY": arkWriteOnly, "READ_WRITE": arkReadWrite,
	"CREATE": arkCreate, "TRUNC": arkTruncate, "APPEND": arkAppend, "DIR": arkDirectory,
}
var arkFileWhence = map[string]int{"SEEK_SET": 0, "SEEK_CUR": 1, "SEEK_END": 2}

func (ctx *pandaExecCtx) fileIO(method string, args []pandaVal) pandaVal {
	op := strings.TrimSuffix(method, "Sync")
	sync := op != method || op == "lseek"
	args, callback := arkCallback(args, sync)
	if ctx.rt == nil {
		ctx.unsupported = "fileIo requires an active runtime"
		return pandaVal{}
	}
	if callback.kind == pvFunc && len(ctx.jobs) >= 256 {
		ctx.unsupported = "fileIo callback job limit"
		return pandaVal{}
	}
	fs := &ctx.rt.files
	fs.mu.Lock()
	fs.initLocked()
	var value pandaVal
	var change arkFileChange
	err := arkFileBadArg
	if len(args) > 0 {
		switch op {
		case "read", "write":
			value, change, err = fs.transfer(op == "write", args)
		case "close", "lseek", "fsync", "fdatasync":
			value, err = fs.descriptor(op, args)
		case "stat", "lstat", "truncate":
			value, change, err = fs.statOrTruncate(op, args)
		case "open", "access", "mkdir", "listFile", "rmdir", "unlink", "readText":
			if args[0].kind == pvStr {
				var name string
				if name, err = arkFilePath(args[0].s); err == arkFileOK {
					value, change, err = fs.pathOperation(op, name, args[1:])
				}
			}
		default:
			ctx.unsupported = "unsupported fileIo." + method
		}
	}
	notify := ctx.rt.OnFileChange
	if notify != nil && change.op == "write" {
		change.data = bytes.Clone(change.data)
	}
	fs.mu.Unlock()
	if notify != nil && change.op != "" && err == arkFileOK {
		notify(change.op, change.path, change.data)
	}
	return ctx.hostResult("fileIo."+method, sync, callback, value, int64(err), arkFileMessages[err])
}

func (fs *arkFiles) pathOperation(op, name string, args []pandaVal) (pandaVal, arkFileChange, arkFileError) {
	var none arkFileChange
	switch op {
	case "open":
		mode, ok := arkOptionalNumber(args, 1<<30, 0)
		if !ok {
			break
		}
		fd, change, err := fs.open(name, mode)
		if err != arkFileOK {
			return pandaVal{}, none, err
		}
		return pandaVal{kind: pvObj, s: "ArkFile", i: fd, props: map[string]pandaVal{
			"fd": {kind: pvInt, i: fd}, "path": {kind: pvStr, s: name}, "name": {kind: pvStr, s: path.Base(name)},
			"getParent": {kind: pvArkComp, s: "ArkFile.getParent"},
		}}, change, arkFileOK
	case "access":
		if _, ok := arkOptionalNumber(args, 3, 0); !ok {
			break
		}
		_, err := fs.node(name)
		if err == arkFileNotFound || err == arkFileNotDir {
			return pandaBool(false), none, arkFileOK
		}
		return pandaBool(err == arkFileOK), none, err
	case "mkdir":
		if len(args) > 1 || len(args) == 1 && args[0].kind != pvUndef && args[0].kind != pvBool {
			break
		}
		created, err := fs.mkdir(name, len(args) == 1 && args[0].truthy())
		if created {
			return pandaVal{}, arkFileChange{op: "mkdir", path: name}, err
		}
		return pandaVal{}, none, err
	case "unlink", "rmdir":
		if len(args) != 0 {
			break
		}
		if err := fs.remove(name, op == "rmdir"); err != arkFileOK {
			return pandaVal{}, none, err
		}
		return pandaVal{}, arkFileChange{op: "remove", path: name}, arkFileOK
	case "listFile":
		recursive, maxEntries := false, 0
		if len(args) > 1 || len(args) == 1 && args[0].kind != pvUndef && args[0].kind != pvObj {
			break
		}
		if len(args) == 1 {
			opts := args[0].props
			recursive = opts["recursion"].truthy()
			if opts["filter"].kind != pvUndef {
				break
			}
			if n := opts["listNum"]; n.kind != pvUndef {
				var ok bool
				maxEntries, ok = arkNumber(n, 1<<30)
				if !ok {
					break
				}
			}
		}
		entries, err := fs.list(name, recursive)
		if err != arkFileOK {
			return pandaVal{}, none, err
		}
		if maxEntries > 0 && maxEntries < len(entries) {
			entries = entries[:maxEntries]
		}
		result := emptyArray()
		for i, entry := range entries {
			result.storeIndex(i, pandaVal{kind: pvStr, s: entry.Name})
		}
		return result, none, arkFileOK
	case "readText":
		node, err := fs.node(name)
		if err != arkFileOK {
			return pandaVal{}, none, err
		}
		if node.dir {
			return pandaVal{}, none, arkFileIsDir
		}
		offset, length, ok := arkIOOptions(args, maxArkFileBytes, true)
		if !ok {
			break
		}
		start := min(max(0, offset), len(node.data))
		end := min(start+length, len(node.data))
		return pandaVal{kind: pvStr, s: strings.ToValidUTF8(string(node.data[start:end]), "\uFFFD")}, none, arkFileOK
	}
	return pandaVal{}, none, arkFileBadArg
}

func arkOptionalNumber(args []pandaVal, limit, defaultValue int) (int, bool) {
	if len(args) == 0 || len(args) == 1 && args[0].kind == pvUndef {
		return defaultValue, true
	}
	if len(args) != 1 {
		return 0, false
	}
	return arkNumber(args[0], limit)
}

func arkFileFD(v pandaVal) int64 {
	if v.kind == pvObj && v.s == "ArkFile" {
		return v.i
	}
	if fd, ok := arkNumber(v, 1<<30); ok {
		return int64(fd)
	}
	return -1
}

func (fs *arkFiles) statOrTruncate(op string, args []pandaVal) (pandaVal, arkFileChange, arkFileError) {
	var none arkFileChange
	if op != "truncate" && len(args) != 1 {
		return pandaVal{}, none, arkFileBadArg
	}
	var node *arkFileNode
	var name string
	if args[0].kind == pvStr {
		var err arkFileError
		name, err = arkFilePath(args[0].s)
		if err != arkFileOK {
			return pandaVal{}, none, err
		}
		node, err = fs.node(name)
		if err != arkFileOK {
			return pandaVal{}, none, err
		}
	} else {
		file := fs.fds[arkFileFD(args[0])]
		if file == nil || op == "truncate" && file.mode&3 == 0 {
			return pandaVal{}, none, arkFileBadFD
		}
		node, name = file.node, file.path
	}
	if op != "truncate" {
		return pandaVal{kind: pvObj, s: "ArkFileStat", props: map[string]pandaVal{
			"size": arkInt(len(node.data)), "isDirectory": {kind: pvArkComp, s: "ArkFileStat.isDirectory"},
			"isFile": {kind: pvArkComp, s: "ArkFileStat.isFile"},
		}, i: pandaBool(node.dir).i}, none, arkFileOK
	}
	if node.dir {
		return pandaVal{}, none, arkFileIsDir
	}
	n, ok := arkOptionalNumber(args[1:], maxArkFileBytes, 0)
	if !ok {
		return pandaVal{}, none, arkFileBadArg
	}
	if n == len(node.data) {
		return pandaVal{}, none, arkFileOK
	}
	err := fs.resize(node, n)
	if err == arkFileOK && fs.nodes[name] == node {
		return pandaVal{}, arkFileChange{op: "write", path: name, data: node.data}, err
	}
	return pandaVal{}, none, err
}

func (fs *arkFiles) descriptor(op string, args []pandaVal) (pandaVal, arkFileError) {
	fd := arkFileFD(args[0])
	file := fs.fds[fd]
	if file == nil {
		return pandaVal{}, arkFileBadFD
	}
	if op != "lseek" {
		if len(args) != 1 {
			return pandaVal{}, arkFileBadArg
		}
		if op == "close" {
			return pandaVal{}, fs.close(fd)
		}
		// The host receives each completed mutation eagerly.
		return pandaVal{}, arkFileOK
	}
	if len(args) < 2 || file.node.dir || args[1].kind != pvInt && args[1].kind != pvFloat {
		return pandaVal{}, arkFileBadArg
	}
	whence, ok := arkOptionalNumber(args[2:], 2, 0)
	if !ok {
		return pandaVal{}, arkFileBadArg
	}
	offset, _ := args[1].asNumber()
	switch whence {
	case 1:
		offset += float64(file.pos)
	case 2:
		offset += float64(len(file.node.data))
	}
	n, ok := arkNumber(pandaFloat(offset), maxArkFileBytes)
	if !ok {
		return pandaVal{}, arkFileInvalid
	}
	file.pos = n
	return arkInt(n), arkFileOK
}

func arkIOOptions(args []pandaVal, size int, text bool) (offset, length int, ok bool) {
	offset, length = -1, size
	if len(args) == 0 || len(args) == 1 && args[0].kind == pvUndef {
		return offset, length, true
	}
	if len(args) != 1 || args[0].kind != pvObj {
		return 0, 0, false
	}
	opts := args[0].props
	if v := opts["offset"]; v.kind != pvUndef {
		offset, ok = arkNumber(v, maxArkFileBytes)
		if !ok {
			return 0, 0, false
		}
	}
	if v := opts["length"]; v.kind != pvUndef {
		length, ok = arkNumber(v, size)
		if !ok {
			return 0, 0, false
		}
	}
	if v := opts["encoding"]; text && v.kind != pvUndef && (v.kind != pvStr || !strings.EqualFold(v.s, "utf-8")) {
		return 0, 0, false
	}
	return offset, length, true
}

func (fs *arkFiles) transfer(write bool, args []pandaVal) (pandaVal, arkFileChange, arkFileError) {
	var none arkFileChange
	if len(args) < 2 {
		return pandaVal{}, none, arkFileBadArg
	}
	file := fs.fds[arkFileFD(args[0])]
	if file == nil || write && file.mode&3 == 0 || !write && file.mode&3 == arkWriteOnly {
		return pandaVal{}, none, arkFileBadFD
	}
	if file.node.dir {
		return pandaVal{}, none, arkFileIsDir
	}
	var buffer []byte
	text := write && args[1].kind == pvStr
	if text {
		if len(args[1].s) > maxArkFileBytes {
			return pandaVal{}, none, arkFileTooLarge
		}
		buffer = []byte(args[1].s)
	} else if args[1].byteBuffer() != nil {
		buffer = args[1].byteBuffer().data
	} else {
		return pandaVal{}, none, arkFileBadArg
	}
	offset, n, ok := arkIOOptions(args[2:], len(buffer), text)
	if !ok {
		return pandaVal{}, none, arkFileBadArg
	}
	pos := offset
	if pos < 0 {
		pos = file.pos
	}
	node := file.node
	var change arkFileChange
	if write {
		if n == 0 {
			return arkInt(0), none, arkFileOK
		}
		if file.mode&arkAppend != 0 {
			pos = len(node.data)
		}
		if pos+n > len(node.data) {
			if err := fs.resize(node, pos+n); err != arkFileOK {
				return pandaVal{}, none, err
			}
		}
		copy(node.data[pos:pos+n], buffer)
		if fs.nodes[file.path] == node {
			change = arkFileChange{op: "write", path: file.path, data: node.data}
		}
	} else if pos >= len(node.data) {
		n = 0
	} else {
		n = copy(buffer[:n], node.data[pos:])
	}
	if offset < 0 {
		file.pos = pos + n
	}
	return arkInt(n), change, arkFileOK
}
