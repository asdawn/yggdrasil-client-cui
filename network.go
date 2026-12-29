package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"reliquia/server/internal/contract"
	"reliquia/server/internal/wire"
)

// Only advertise features handled by the terminal client. In particular we
// must not resume a graphical client's private encounter on login.
const capabilities = contract.RequiredCaps | contract.BitCombat | contract.BitItems |
	contract.BitParty | contract.BitFormation | contract.BitMobView | contract.BitSocial |
	contract.BitTraining | contract.BitLoot | contract.BitFieldUI | contract.BitTactics | contract.BitMaze

type fields map[byte]wire.Field

func (f fields) n(tag byte) int {
	v := f[tag]
	switch len(v.Val) {
	case 1:
		return int(v.Val[0])
	case 2:
		x, _ := wire.U16(v)
		return int(x)
	case 4:
		x, _ := wire.U32(v)
		return int(x)
	}
	return 0
}

func (f fields) q(tag byte) int64    { return contract.JoinQ(uint32(f.n(tag)), uint32(f.n(tag+1))) }
func (f fields) str(tag byte) string { s, _ := wire.Str(f[tag]); return s }

type message struct {
	id  uint16
	f   fields
	err error
}

func readMessage(r io.Reader) (uint16, fields, error) {
	var buf [wire.HeadLen + wire.MaxBody]byte
	if _, err := io.ReadFull(r, buf[:wire.HeadLen]); err != nil {
		return 0, nil, err
	}
	n := int(binary.LittleEndian.Uint16(buf[5:]))
	if n > wire.MaxBody {
		return 0, nil, wire.ErrBody
	}
	if _, err := io.ReadFull(r, buf[wire.HeadLen:wire.HeadLen+n]); err != nil {
		return 0, nil, err
	}
	frame, _, err := wire.Decode(buf[:wire.HeadLen+n])
	if err != nil {
		return 0, nil, err
	}
	fs, err := wire.Parse(frame.Body)
	if err != nil {
		return 0, nil, err
	}
	m := wire.FieldMap(fs)
	if len(m) != len(fs) {
		return 0, nil, errors.New("重复的协议字段")
	}
	return frame.ID, m, nil
}

// One receiver per connection. The UI owns writes and all mutable game state.
type link struct {
	net.Conn
	incoming chan message
	done     chan struct{}
	seq      uint16
}

func (l *link) close() {
	close(l.done)
	l.Conn.Close()
}

func (l *link) receive() {
	for {
		l.SetReadDeadline(time.Now().Add(30 * time.Second))
		id, f, err := readMessage(l)
		select {
		case l.incoming <- message{id, f, err}:
		case <-l.done:
			return
		}
		if err != nil {
			return
		}
	}
}

func (l *link) write(id uint16, b *wire.Builder) error {
	body, err := b.Bytes()
	if err != nil {
		return err
	}
	l.seq++
	packet, err := wire.Encode(id, l.seq, body)
	if err != nil {
		return err
	}
	l.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err = l.Write(packet)
	return err
}

type loginResult struct {
	link *link
	err  error
}

func connect(ctx context.Context, addr, world, digest, account, pass string, register bool) (*link, error) {
	dialer := net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	l := &link{Conn: conn, incoming: make(chan message, 128), done: make(chan struct{})}
	ok := false
	defer func() {
		if !ok {
			l.close()
		}
	}()
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	request := func(id, want uint16, b *wire.Builder) (fields, error) {
		if err := l.write(id, b); err != nil {
			return nil, err
		}
		got, f, err := readMessage(conn)
		if err != nil {
			return nil, err
		}
		if got == wire.MsgError {
			return nil, errors.New(reason(f.n(1)))
		}
		if got != want {
			return nil, fmt.Errorf("握手失败 %04x，请核对服务端与世界名", got)
		}
		return f, nil
	}
	var hello, offer, auth wire.Builder
	hello.U16(1, contract.NextWire)
	if _, err = request(wire.MsgHello, wire.MsgWelcome, &hello); err != nil {
		return nil, err
	}
	if err = offer.Str(1, world); err != nil {
		return nil, err
	}
	offer.U16(2, contract.NextWire)
	offer.U32(3, capabilities)
	ready, err := request(wire.MsgCaps, wire.MsgReady, &offer)
	if err != nil {
		return nil, err
	}
	if ready.str(1) != world || ready.n(2) != contract.NextWire || ready.n(4)&capabilities != capabilities || ready.str(5) != digest {
		return nil, errors.New("服务端规则或协议能力不匹配，请使用相同版本的 next")
	}
	if err = auth.Str(1, account); err != nil {
		return nil, err
	}
	if err = auth.Str(2, pass); err != nil {
		return nil, err
	}
	op := uint16(wire.MsgLogin)
	if register {
		op = wire.MsgReg
	}
	if _, err = request(op, wire.MsgAuthOK, &auth); err != nil {
		return nil, err
	}
	ok = true
	go l.receive()
	return l, nil
}

func reason(code int) string {
	reasons := map[int]string{
		contract.CodeFormat: "请检查输入格式", contract.CodePhase: "当前场景无法操作",
		contract.CodeCaps:  "角色仍在副本中，请用原客户端继续或稍后再试",
		contract.CodeOwner: "账号、口令或归属不符", contract.CodeName: "名字已被使用",
		contract.CodeFull: "名额已满", contract.CodeBusy: "正在行动，请稍候",
		contract.CodeRevision: "信息已变化，请重试", contract.CodeDiffOp: "动作序号不符，请重新选角",
		contract.CodeScene: "场景已改变，请重新选角", contract.CodeQuote: "报价失效，请重新询价",
		contract.CodeSpace: "背包空间不足", contract.CodeBalance: "AQUA 不足", contract.CodeRange: "距离过远或路线不通",
		contract.CodeClosed: "此操作尚未开放或正在冷却", contract.CodeClaimed: "已经领取或加入",
		contract.CodeUnmet: "尚未满足条件", contract.CodeMissing: "目标已消失", contract.CodeLeave: "请先退出原角色",
		contract.CodeBound: "绑定物品无法转移",
	}
	if s := reasons[code]; s != "" {
		return s
	}
	return fmt.Sprintf("服务端拒绝了操作 (%d)", code)
}
