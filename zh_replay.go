package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/journal"
	"github.com/syndtr/goleveldb/leveldb/opt"
	"github.com/syndtr/goleveldb/leveldb/storage"
)

var unreadableDB = errors.New("无法安全读取缓存数据库，请彻底退出客户端后重试。")

// Chromium 复用日志时，清单可能已经记录了日志中的序号。
// goleveldb 将清单序号作为回放下限。仅在完整连续的单份日志覆盖该序号时，
// 在内存清单末尾补充回放起点，原日志仍由数据库严格校验并完整回放。
type replayStorage struct {
	storage.Storage
	manifest storage.FileDesc
	data     []byte
}
type manifestReader struct{ *bytes.Reader }

func (manifestReader) Close() error { return nil }
func (s replayStorage) Open(fd storage.FileDesc) (storage.Reader, error) {
	if fd == s.manifest {
		return manifestReader{bytes.NewReader(s.data)}, nil
	}
	return s.Storage.Open(fd)
}

type manifestState struct{ log, prev, seq uint64 }

// 解读 LevelDB VersionEdit，只提取日志编号和最后序号。未知标签不适用此兼容方式。
func (s *manifestState) read(data []byte) error {
	r := bytes.NewReader(data)
	for r.Len() > 0 {
		tag, e := binary.ReadUvarint(r)
		if e != nil {
			return unreadableDB
		}
		var format string
		switch tag {
		case 1:
			format = "s"
		case 2, 3, 4, 9:
			format = "n"
		case 5:
			format = "ns"
		case 6:
			format = "nn"
		case 7:
			format = "nnnss"
		default:
			return unreadableDB
		}
		for _, kind := range format {
			n, e := binary.ReadUvarint(r)
			if e != nil {
				return unreadableDB
			}
			if kind == 's' {
				if n > uint64(r.Len()) {
					return unreadableDB
				}
				r.Seek(int64(n), io.SeekCurrent)
			}
			switch tag {
			case 2:
				s.log = n
			case 4:
				s.seq = n
			case 9:
				s.prev = n
			}
		}
	}
	return nil
}

type recordDrops struct{ dropped bool }

func (d *recordDrops) Drop(error) { d.dropped = true }

func scanRecords(st storage.Storage, fd storage.FileDesc, visit func([]byte) error) error {
	f, e := st.Open(fd)
	if e != nil {
		return e
	}
	defer f.Close()
	var drops recordDrops
	j := journal.NewReader(f, &drops, true, true)
	for {
		r, e := j.Next()
		if drops.dropped {
			return unreadableDB
		}
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		b, e := io.ReadAll(io.LimitReader(r, 32<<20))
		if e != nil || len(b) >= 32<<20 {
			return unreadableDB
		}
		if e = visit(b); e != nil {
			return e
		}
	}
}

func replayView(st storage.Storage) (storage.Storage, error) {
	fd, e := st.GetMeta()
	if e != nil {
		return nil, e
	}
	var state manifestState
	var buf bytes.Buffer
	w := journal.NewWriter(&buf)
	appendRecord := func(b []byte) error {
		r, e := w.Next()
		if e != nil {
			return e
		}
		_, e = r.Write(b)
		return e
	}
	e = scanRecords(st, fd, func(b []byte) error {
		if buf.Len() > 32<<20 || state.read(b) != nil {
			return unreadableDB
		}
		return appendRecord(b)
	})
	if e != nil || state.log == 0 || state.prev != 0 {
		return nil, unreadableDB
	}
	logs, e := st.List(storage.TypeJournal)
	if e != nil {
		return nil, e
	}
	for _, log := range logs {
		if uint64(log.Num) > state.log {
			return nil, unreadableDB
		}
	}
	var first, next uint64
	e = scanRecords(st, storage.FileDesc{Type: storage.TypeJournal, Num: int64(state.log)}, func(b []byte) error {
		if len(b) < 12 {
			return unreadableDB
		}
		seq := binary.LittleEndian.Uint64(b)
		count := uint64(binary.LittleEndian.Uint32(b[8:]))
		var batch leveldb.Batch
		if seq == 0 || seq >= 1<<56 || count == 0 || seq+count >= 1<<56 || batch.Load(b[12:]) != nil || uint64(batch.Len()) != count {
			return unreadableDB
		}
		if first == 0 {
			first = seq
		} else if seq != next {
			return unreadableDB
		}
		next = seq + count
		return nil
	})
	if e != nil || first == 0 || state.seq <= first || state.seq >= next {
		return nil, unreadableDB
	}
	if appendRecord(binary.AppendUvarint([]byte{4}, first-1)) != nil || w.Close() != nil {
		return nil, unreadableDB
	}
	return replayStorage{st, fd, buf.Bytes()}, nil
}

func writeLanguage(st storage.Storage) error {
	opts := &opt.Options{ErrorIfMissing: true, Strict: opt.StrictAll, ReadOnly: true}
	probe, e := leveldb.Open(st, opts)
	if e != nil {
		if !strings.Contains(e.Error(), "batch corrupted: invalid sequence number") {
			return unreadableDB
		}
		st, e = replayView(st)
		if e != nil {
			return unreadableDB
		}
		probe, e = leveldb.Open(st, opts)
		if e != nil {
			return unreadableDB
		}
	}
	// 持有目录锁，在只读视图中准备完整批次，格式检查失败时不触发可写恢复。
	batch := new(leveldb.Batch)
	err := prepareLanguage(probe, batch)
	if probe.Close() != nil {
		return unreadableDB
	}
	if err != nil {
		return err
	}
	opts.ReadOnly = false
	db, e := leveldb.Open(st, opts)
	if e != nil {
		return unreadableDB
	}
	writeErr := db.Write(batch, &opt.WriteOptions{Sync: true})
	if db.Close() != nil || writeErr != nil {
		return diskErr
	}
	return nil
}
