package envelope

import (
	"slices"
	"sort"
	"strings"

	"github.com/agentfeedback/agentfeedback/v4/pkg/schema"
)

// docs/implementation-rules/pkg-envelope.md#warnings-budget
type details struct {
	root *node
}

type node struct {
	own      []entry
	children map[string]*node
}

type entry struct {
	code    string
	message string
}

func newDetails() *details { return &details{root: &node{}} }

func (n *node) child(token string) *node {
	if c, ok := n.children[token]; ok {
		return c
	}
	if n.children == nil {
		n.children = map[string]*node{}
	}
	c := &node{}
	n.children[token] = c
	return c
}

func (n *node) add(code, message string) {
	n.own = append(n.own, entry{code, message})
}

func (d *details) at(path ...string) *node {
	n := d.root
	for _, token := range path {
		n = n.child(token)
	}
	return n
}

func (d *details) lookup(path []string) *node {
	n := d.root
	for _, token := range path {
		c, ok := n.children[token]
		if !ok {
			return nil
		}
		n = c
	}
	return n
}

func (d *details) add(path []string, code, message string) {
	d.at(path...).add(code, message)
}

func (d *details) detach(path []string) *node {
	if len(path) == 0 {
		return nil
	}
	parent := d.lookup(path[:len(path)-1])
	if parent == nil {
		return nil
	}
	token := path[len(path)-1]
	n, ok := parent.children[token]
	if ok {
		delete(parent.children, token)
	}
	return n
}

func (d *details) remap(old, new []string) {
	moved := d.detach(old)
	if moved == nil {
		return
	}
	merge(d.at(new...), moved)
}

func merge(dst, src *node) {
	dst.own = append(dst.own, src.own...)
	for token, c := range src.children {
		if existing, ok := dst.children[token]; ok {
			merge(existing, c)
		} else {
			if dst.children == nil {
				dst.children = map[string]*node{}
			}
			dst.children[token] = c
		}
	}
}

func (d *details) collapse(path []string) {
	n := d.lookup(path)
	if n == nil {
		return
	}
	for _, c := range n.children {
		gather(n, c)
	}
	n.children = nil
}

func gather(dst, src *node) {
	dst.own = append(dst.own, src.own...)
	for _, c := range src.children {
		gather(dst, c)
	}
}

func (d *details) flatten() []schema.Detail {
	var out []schema.Detail
	var walk func(n *node, pointer string)
	walk = func(n *node, pointer string) {
		for _, e := range n.own {
			out = append(out, schema.Detail{Code: e.code, Pointer: pointer, Message: e.message})
		}
		tokens := make([]string, 0, len(n.children))
		for token := range n.children {
			tokens = append(tokens, token)
		}
		slices.Sort(tokens)
		for _, token := range tokens {
			walk(n.children[token], pointer+"/"+schema.EscapeToken(token))
		}
	}
	walk(d.root, "")
	sort.SliceStable(out, func(i, j int) bool {
		if c := strings.Compare(out[i].Pointer, out[j].Pointer); c != 0 {
			return c < 0
		}
		return out[i].Code < out[j].Code
	})
	return out
}
