package udpui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

var (
	fieldBox = s.Of(
		s.Width(s.Fill), s.Gap(8), s.Padding(8), s.Radius(6),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	)
	badgeStyle = s.Of(s.MinWidth(90), s.NoWrap(true))
)

// field は固定長の 1 項目の入力。
type field struct {
	name, kind, length, value *ui.Signal[string]
}

func newField() *field {
	return &field{
		name:   ui.NewSignal(""),
		kind:   ui.NewSignal(string(domain.FieldTypeString)),
		length: ui.NewSignal("1"),
		value:  ui.NewSignal(""),
	}
}

func (f *field) toDomain() domain.Field {
	return domain.Field{Name: f.name.Get(), Type: domain.FieldType(f.kind.Get()), Value: f.value.Get(), Length: number(f.length)}
}

// sendForm は送信フォーム。形式ごとの入力は、形式を切り替えても残す。
type sendForm struct {
	screen     *Screen
	sender     Sender
	host, port *ui.Signal[string]
	encoding   *ui.Signal[domain.PayloadEncoding]
	text, json *ui.Signal[string]
	endianness *ui.Signal[string]
	fields     *ui.Signal[[]*field]
	sending    *ui.Signal[bool]
	result     *ui.Signal[string]
}

func newSendForm(sc *Screen, sender Sender) *sendForm {
	return &sendForm{
		screen:     sc,
		sender:     sender,
		host:       ui.NewSignal(""),
		port:       ui.NewSignal(""),
		encoding:   ui.NewSignal(domain.EncodingText),
		text:       ui.NewSignal(""),
		json:       ui.NewSignal(""),
		endianness: ui.NewSignal(string(domain.EndiannessBig)),
		fields:     ui.NewSignalFunc([]*field(nil), nil),
		sending:    ui.NewSignal(false),
		result:     ui.NewSignal(""),
	}
}

func (f *sendForm) view() {
	ui.Row().Style(row).Children(func() {
		labeled("Host", func() ui.Element {
			return ui.TextInput(f.host).Placeholder("127.0.0.1").OnSubmit(f.submit).Style(s.Grow(1))
		}).Style(s.Grow(1))
		labeled("Port", func() ui.Element {
			return ui.TextInput(f.port).Placeholder("12345").OnSubmit(f.submit).Style(s.Width(100))
		})
	})
	labeled("Encoding", func() ui.Element { return encodingRadios(f.encoding) })

	is := func(e domain.PayloadEncoding) func() bool { return func() bool { return f.encoding.Get() == e } }
	payload := func(value *ui.Signal[string], placeholder string) func() {
		return func() {
			ui.TextArea(value).Placeholder(placeholder).OnSubmit(f.submit).Label("Payload").
				Style(s.Width(s.Fill), s.Grow(1), s.Font("monospace"))
		}
	}
	ui.Show(is(domain.EncodingText), payload(f.text, "Enter payload..."))
	ui.Show(is(domain.EncodingJSON), payload(f.json, `{"key": "value"}`))
	ui.Show(is(domain.EncodingFixed), f.fieldsView)

	ui.Row().Style(row).Children(func() {
		ui.PrimaryButton(func() string {
			if f.sending.Get() {
				return "Sending..."
			}
			return "Send Packet"
		}).Disabled(f.sending).OnClick(f.submit)
		ui.Text(f.result).Style(muted)
	})
}

func (f *sendForm) fieldsView() {
	ui.Row().Style(row).Children(func() {
		ui.Button("Add Field").OnClick(func() { f.fields.Set(append(slices.Clone(f.fields.Peek()), newField())) })
		ui.SelectNamed(f.endianness, []string{string(domain.EndiannessBig), string(domain.EndiannessLittle)},
			func(v string) string { return v + "-endian" }).Label("Byte order")
		ui.Text(func() string {
			total := 0
			for _, item := range f.fields.Get() {
				d := item.toDomain()
				total += d.Size()
			}
			return fmt.Sprintf("Total: %d bytes", total)
		}).Style(muted)
	})
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Gap(8)).Children(func() {
		ui.For(f.fields, func(item *field) *field { return item }, f.fieldView)
	})
}

func (f *sendForm) fieldView(item *field) {
	// 同じ名前の欄が並ぶので、何番目かを付けて区別できるようにする。
	position := func() int { return slices.Index(f.fields.Get(), item) + 1 }
	label := func(name string) func() string {
		return func() string { return fmt.Sprintf("Field %d %s", position(), name) }
	}
	ui.Column().Style(fieldBox).Children(func() {
		ui.Row().Style(row).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("#%d", position()) }).Style(muted)
			ui.TextInput(item.name).Placeholder("field name").Label(label("name")).Style(s.Grow(1))
			types := make([]string, len(domain.FieldTypes))
			for i, t := range domain.FieldTypes {
				types[i] = string(t)
			}
			ui.Select(item.kind, types).Label(label("type")).Style(s.Width(110))
			ui.Show(func() bool { d := item.toDomain(); return d.VariableLength() }, func() {
				ui.TextInput(item.length).Placeholder("length").Label(label("length")).Style(s.Width(70))
			})
			ui.Button("Delete").Label(func() string { return fmt.Sprintf("Delete field %d", position()) }).OnClick(func() {
				f.fields.Set(slices.DeleteFunc(slices.Clone(f.fields.Peek()), func(other *field) bool { return other == item }))
			})
		})
		ui.Row().Style(row).Children(func() {
			status := ui.NewMemo(func() valueStatus { return checkValue(item.toDomain()) })
			input := ui.TextInput(item.value).Placeholder("value").Label(label("value"))
			input.Invalid(func() bool { return status.Get().problem }).Style(s.Grow(1))
			badge := ui.Text(func() string { return status.Get().text }).Style(badgeStyle, s.Dynamic(func() s.Attr {
				if status.Get().problem {
					return s.TextColor(s.Palette.Danger)
				}
				return s.TextColor(s.Palette.TextMuted)
			}))
			input.DescribedBy(badge)
		})
	})
}

// valueStatus は固定長の項目の値の状態。
type valueStatus struct {
	text    string
	problem bool
}

// checkValue は値の大きさか、送信できない理由を返す。まだ入力していない数値は誤りにしない。
func checkValue(f domain.Field) valueStatus {
	n, err := f.ValueSize()
	if f.VariableLength() {
		switch {
		case err == nil:
			return valueStatus{text: fmt.Sprintf("%d/%d", n, f.Length), problem: n > f.Length}
		case f.Type == domain.FieldTypeBytes:
			return valueStatus{text: "invalid hex", problem: true}
		default:
			return valueStatus{text: "non-ASCII", problem: true}
		}
	}
	switch {
	case err == nil || f.Value == "":
		return valueStatus{text: fmt.Sprintf("%d bytes", f.Size())}
	case errors.Is(err, strconv.ErrRange):
		return valueStatus{text: "out of range", problem: true}
	default:
		return valueStatus{text: "invalid number", problem: true}
	}
}

func (f *sendForm) request() *domain.SendRequest {
	payload := f.text
	if f.encoding.Peek() == domain.EncodingJSON {
		payload = f.json
	}
	req := &domain.SendRequest{
		Host:       f.host.Peek(),
		Port:       number(f.port),
		Encoding:   f.encoding.Peek(),
		Payload:    payload.Peek(),
		Endianness: domain.Endianness(f.endianness.Peek()),
	}
	for _, item := range f.fields.Peek() {
		req.Fields = append(req.Fields, item.toDomain())
	}
	return req
}

func (f *sendForm) submit() {
	if f.sending.Peek() {
		return // Enter でも呼ばれるので、ボタンの無効化だけでは防げない。
	}
	f.sending.Set(true)
	f.result.Set("")
	req := f.request()
	async.Run(f.screen.c, f.screen.runner, func() (int, error) { return f.sender.Send(req) }, func(n int, err error) {
		f.sending.Set(false)
		if err != nil {
			widgets.NotifyError(f.screen.c, "Failed to send packet", err)
			return
		}
		f.result.Set(fmt.Sprintf("Sent %d bytes to %s:%d", n, req.Host, req.Port))
	})
}
