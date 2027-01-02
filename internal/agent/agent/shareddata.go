package agent

// shareddata.go —— 基座的**自描述共享数据段**。
// # 为什么需要
// 状态/元数据里有一类数据是**类型私有**的（例如驻留子列表、后续其它类型的运行态）。
// 让 mainagent 去 import resident 取数据会打破类型隔离；让基座写死字段又会让基座
// 认识具体类型。正确形态：类型在自己的 init/装配期向基座注册一个 provider，
// 基座不解释 payload，只把每段数据加上**固定长度头部**（自描述类型名/版本/长度/校验），
// 拼成一条共享数据段；消费方读头部即可知道如何解析后续 payload。
//
// # 段的二进制布局（大端）
//
//	偏移  长度  字段
//	0     4     magic        = "HGD1"
//	4     2     headerLen    = 32（固定）
//	6     1     format       （1 = JSON）
//	7     1     flags        （保留）
//	8     4     version      （provider 声明的 schema 版本）
//	12    4     nameLen      （类型名 UTF-8 字节数）
//	16    8     payloadLen   （payload 字节数）
//	24    4     crc32        （IEEE，覆盖 typeName + payload）
//	28    4     reserved     （= 0）
//	32..        typeName（nameLen 字节）+ payload（payloadLen 字节）
//
// 头部固定 32 字节，因此消费方先读固定头，再按 nameLen/payloadLen 切片即可；
// 不需要事先知道类型列表，也不会依赖 JSON 字段顺序。

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"log"
	"sort"
	"strings"
	"sync"
)

const (
	// SharedDataHeaderSize 是每个自描述数据段的固定头部长度。
	SharedDataHeaderSize = 32
	// SharedDataMagic 是段头魔数（4 字节）。
	SharedDataMagic = "HGD1"
	// SharedDataFormatJSON 表示 payload 是 UTF-8 JSON。
	SharedDataFormatJSON uint8 = 1
)

// SharedDataFunc 返回某类型当前的共享数据 payload。
// root 是收集状态面的根 agent（provider 用它读本类型的根载体/实例表）。
// 返回的 payload 只由注册类型自己解释；基座只校验/封装头部。
type SharedDataFunc func(root *Agent) (payload []byte, err error)

// SharedDataSegment 是解码后的一个自描述段。
type SharedDataSegment struct {
	TypeName string
	Version  uint32
	Format   uint8
	Flags    uint8
	Payload  []byte
	CRC32    uint32
}

type sharedDataProvider struct {
	typeName string
	format   uint8
	version  uint32
	fn       SharedDataFunc
}

var sharedDataRegistry = struct {
	mu     sync.RWMutex
	byType map[string]sharedDataProvider
}{
	byType: map[string]sharedDataProvider{},
}

// RegisterSharedData 注册某类型的共享数据 provider（装配期调用一次）。
// 同一个类型名重复注册会被拒绝：两个包声称同一段共享数据是计划错误。
func RegisterSharedData(typeName string, format uint8, version uint32, fn SharedDataFunc) error {
	typeName = strings.TrimSpace(typeName)
	if typeName == "" {
		return fmt.Errorf("shareddata: 类型名不能为空")
	}
	if fn == nil {
		return fmt.Errorf("shareddata: 类型 %q 的 provider 不能为空", typeName)
	}
	if format == 0 {
		format = SharedDataFormatJSON
	}
	sharedDataRegistry.mu.Lock()
	defer sharedDataRegistry.mu.Unlock()
	if _, dup := sharedDataRegistry.byType[typeName]; dup {
		return fmt.Errorf("shareddata: 类型 %q 已注册共享数据", typeName)
	}
	sharedDataRegistry.byType[typeName] = sharedDataProvider{
		typeName: typeName,
		format:   format,
		version:  version,
		fn:       fn,
	}
	return nil
}

// EncodeSharedDataSegment 把单个类型的数据封成自描述段。
func EncodeSharedDataSegment(typeName string, format uint8, version uint32, payload []byte) ([]byte, error) {
	name := []byte(strings.TrimSpace(typeName))
	if len(name) == 0 {
		return nil, errors.New("shareddata: 类型名不能为空")
	}
	if len(name) > int(^uint32(0)) {
		return nil, errors.New("shareddata: 类型名过长")
	}
	if format == 0 {
		format = SharedDataFormatJSON
	}
	seg := make([]byte, SharedDataHeaderSize+len(name)+len(payload))
	copy(seg[0:4], SharedDataMagic)
	binary.BigEndian.PutUint16(seg[4:6], uint16(SharedDataHeaderSize))
	seg[6] = format
	seg[7] = 0
	binary.BigEndian.PutUint32(seg[8:12], version)
	binary.BigEndian.PutUint32(seg[12:16], uint32(len(name)))
	binary.BigEndian.PutUint64(seg[16:24], uint64(len(payload)))
	crc := crc32.NewIEEE()
	_, _ = crc.Write(name)
	_, _ = crc.Write(payload)
	sum := crc.Sum32()
	binary.BigEndian.PutUint32(seg[24:28], sum)
	// 28..31 reserved = 0
	copy(seg[SharedDataHeaderSize:], name)
	copy(seg[SharedDataHeaderSize+len(name):], payload)
	return seg, nil
}

// ParseSharedData 解析拼接后的共享数据段。
// 只读固定头和长度字段，不解释 payload。
func ParseSharedData(raw []byte) ([]SharedDataSegment, error) {
	var out []SharedDataSegment
	off := 0
	for off < len(raw) {
		if len(raw)-off < SharedDataHeaderSize {
			return nil, fmt.Errorf("shareddata: 段头不足（剩余 %d 字节）", len(raw)-off)
		}
		h := raw[off : off+SharedDataHeaderSize]
		if string(h[0:4]) != SharedDataMagic {
			return nil, fmt.Errorf("shareddata: 非法魔数 %q", string(h[0:4]))
		}
		headerLen := int(binary.BigEndian.Uint16(h[4:6]))
		if headerLen != SharedDataHeaderSize {
			return nil, fmt.Errorf("shareddata: 非法头部长度 %d（期望 %d）", headerLen, SharedDataHeaderSize)
		}
		format := h[6]
		flags := h[7]
		version := binary.BigEndian.Uint32(h[8:12])
		nameLen := binary.BigEndian.Uint32(h[12:16])
		payloadLen := binary.BigEndian.Uint64(h[16:24])
		wantCRC := binary.BigEndian.Uint32(h[24:28])
		off += SharedDataHeaderSize
		if uint64(len(raw)-off) < uint64(nameLen) || uint64(len(raw)-off)-uint64(nameLen) < payloadLen {
			return nil, fmt.Errorf("shareddata: 段长度越界")
		}
		name := raw[off : off+int(nameLen)]
		off += int(nameLen)
		payload := raw[off : off+int(payloadLen)]
		off += int(payloadLen)
		crc := crc32.NewIEEE()
		_, _ = crc.Write(name)
		_, _ = crc.Write(payload)
		if got := crc.Sum32(); got != wantCRC {
			return nil, fmt.Errorf("shareddata: 段 %q CRC 不匹配（got %08x want %08x）", string(name), got, wantCRC)
		}
		out = append(out, SharedDataSegment{
			TypeName: string(name),
			Version:  version,
			Format:   format,
			Flags:    flags,
			Payload:  append([]byte(nil), payload...),
			CRC32:    wantCRC,
		})
	}
	return out, nil
}

// collectSharedData 收集全部类型注册的共享数据段，并顺带给出 JSON payload 的按类型解码表。
// 单个 provider 失败/panic 只留痕跳过，不影响其它段与状态面。
func (a *Agent) collectSharedData() (raw []byte, sections map[string]json.RawMessage) {
	sharedDataRegistry.mu.RLock()
	names := make([]string, 0, len(sharedDataRegistry.byType))
	for name := range sharedDataRegistry.byType {
		names = append(names, name)
	}
	sort.Strings(names)
	providers := make([]sharedDataProvider, 0, len(names))
	for _, name := range names {
		providers = append(providers, sharedDataRegistry.byType[name])
	}
	sharedDataRegistry.mu.RUnlock()

	for _, p := range providers {
		payload, err := callSharedDataProvider(p, a)
		if err != nil {
			log.Printf("[agent] shared data %q: provider failed (skipped): %v", p.typeName, err)
			continue
		}
		seg, err := EncodeSharedDataSegment(p.typeName, p.format, p.version, payload)
		if err != nil {
			log.Printf("[agent] shared data %q: encode failed (skipped): %v", p.typeName, err)
			continue
		}
		if parsed, perr := ParseSharedData(seg); perr != nil || len(parsed) != 1 {
			log.Printf("[agent] shared data %q: header self-check failed (skipped): %v", p.typeName, perr)
			continue
		}
		raw = append(raw, seg...)
		if p.format == SharedDataFormatJSON && json.Valid(payload) {
			if sections == nil {
				sections = map[string]json.RawMessage{}
			}
			sections[p.typeName] = append(json.RawMessage(nil), payload...)
		}
	}
	return raw, sections
}

func callSharedDataProvider(p sharedDataProvider, root *Agent) (payload []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return p.fn(root)
}
