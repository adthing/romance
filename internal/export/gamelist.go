package export

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strings"

	"romance/internal/store"
)

// node is a generic XML element, so that everything ES-DE or the user added
// to a gamelist survives.
type node struct {
	name  string
	attrs []xml.Attr
	text  string
	kids  []*node
}

func parseGamelist(b []byte) ([]*node, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	top := &node{}
	stack := []*node{top}
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		cur := stack[len(stack)-1]
		switch t := t.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local, attrs: append([]xml.Attr(nil), t.Attr...)}
			cur.kids = append(cur.kids, n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			cur.text += string(t)
		}
	}
	return top.kids, nil
}

func (n *node) child(name string) *node {
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (n *node) write(b *bytes.Buffer, indent string) {
	b.WriteString(indent + "<" + n.name)
	for _, a := range n.attrs {
		fmt.Fprintf(b, ` %s="`, a.Name.Local)
		xml.EscapeText(b, []byte(a.Value))
		b.WriteByte('"')
	}
	b.WriteByte('>')
	if len(n.kids) == 0 {
		xml.EscapeText(b, []byte(n.text))
	} else {
		b.WriteByte('\n')
		for _, k := range n.kids {
			k.write(b, indent+"\t")
		}
		b.WriteString(indent)
	}
	b.WriteString("</" + n.name + ">\n")
}

func gamelistFields(g *store.Game) [][2]string {
	out := [][2]string{{"name", g.Title()}}
	c := g.Pick(store.MetaKind)
	if c == nil || c.Meta == nil {
		return out
	}
	m := c.Meta
	add := func(k, v string) {
		if v != "" {
			out = append(out, [2]string{k, v})
		}
	}
	add("desc", m.Description)
	add("developer", m.Developer)
	add("publisher", m.Publisher)
	add("genre", m.Genre)
	add("players", m.Players)
	if m.Rating > 0 {
		add("rating", fmt.Sprintf("%.2f", min(m.Rating, 1)))
	}
	if d := strings.ReplaceAll(m.Released, "-", ""); len(d) >= 4 && strings.Trim(d, "0123456789") == "" {
		add("releasedate", (d + "0101")[:max(8, min(len(d), 8))]+"T000000")
	}
	return out
}

// addGamelist merges game details into a system's gamelist.xml. Values the
// user changed in ES-DE are kept.
func (pl *planner) addGamelist(sys string, games []*store.Game) error {
	dest := path.Join("ES-DE", "gamelists", sys, "gamelist.xml")
	op := Op{Dest: dest, Action: Add, System: sys, stamp: "gamelist"}
	name, fi := pl.c.resolve(dest)
	op.existing = name
	var old []byte
	var roots []*node
	if fi != nil {
		var err error
		if old, err = pl.c.root.ReadFile(name); err != nil {
			pl.keep(op, "can't be read")
			return nil
		}
		if roots, err = parseGamelist(old); err != nil {
			pl.keep(op, "isn't valid XML, so it is left alone")
			return nil
		}
		op.Action = Update
	}
	var list *node
	for _, r := range roots {
		if r.name == "gameList" {
			list = r
		}
	}
	if list == nil {
		list = &node{name: "gameList"}
		roots = append(roots, list)
	}
	byPath := map[string]*node{}
	for _, n := range list.kids {
		if p := n.child("path"); p != nil {
			byPath[p.text] = n
		}
	}
	for _, g := range games {
		p := "./" + path.Join(subfolder(g), path.Base(g.Launch))
		n := byPath[p]
		if n == nil {
			n = &node{name: "game", kids: []*node{{name: "path", text: p}}}
			list.kids = append(list.kids, n)
		}
		mk := sys + "/" + p
		before, now := pl.m.Gamelist[mk], map[string]string{}
		for _, f := range gamelistFields(g) {
			c := n.child(f[0])
			if c == nil {
				c = &node{name: f[0]}
				n.kids = append(n.kids, c)
			}
			if last, wrote := before[f[0]]; c.text == "" || wrote && c.text == last {
				c.text = f[1]
			}
			if c.text == f[1] {
				now[f[0]] = f[1]
			}
		}
		pl.p.gamelist[mk] = now
	}
	var b bytes.Buffer
	b.WriteString("<?xml version=\"1.0\"?>\n")
	for _, r := range roots {
		r.write(&b, "")
	}
	op.gamelist, op.Size = b.Bytes(), int64(b.Len())
	if bytes.Equal(old, op.gamelist) {
		op.Action = Same
	}
	pl.want[key(dest)] = "gamelist.xml"
	pl.p.Ops = append(pl.p.Ops, op)
	return nil
}
