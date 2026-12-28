package debugger

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/script/vm"
)

type inspection struct {
	m         *vm.Machine
	frame, pc int
	vars      []vm.Variable
}

func (x inspection) variable(name string) (Variable, error) {
	key := strings.TrimPrefix(name, "self.")
	if strings.ContainsAny(key, ".[") {
		if x.m == nil {
			return Variable{}, errors.New("no live register frame")
		}
		return x.m.InspectValue(x.frame, x.pc, name)
	}
	for _, v := range x.vars {
		if v.Name == key && v.Field == (key != name) {
			return v, nil
		}
	}
	return Variable{}, fmt.Errorf("%s is out of scope", name)
}

func (x inspection) resolve(name string) (constant.Value, error) {
	v, err := x.variable(name)
	if err != nil {
		return nil, err
	}
	return scalar(v)
}

func nilLiteral(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && id.Name == "nil"
}

func (x inspection) compareNil(e ast.Expr, op token.Token, depth int) (constant.Value, error) {
	key, err := keyOf(e, x, depth+1)
	if err != nil {
		return nil, err
	}
	v, err := x.variable(key)
	if err != nil {
		return nil, err
	}
	if !v.IsReference() {
		return nil, fmt.Errorf("cannot compare %s to nil", v.Type)
	}
	return constant.MakeBool((v.Text == "nil") == (op == token.EQL)), nil
}

func scalar(v vm.Variable) (constant.Value, error) {
	switch v.Type {
	case "int":
		n, e := strconv.ParseInt(v.Text, 10, 64)
		return constant.MakeInt64(n), e
	case "float":
		f, e := strconv.ParseFloat(v.Text, 32)
		return constant.MakeFloat64(f), e
	case "bool":
		b, e := strconv.ParseBool(v.Text)
		return constant.MakeBool(b), e
	case "string":
		if v.Truncated {
			return nil, fmt.Errorf("%s exceeds inspection limit", v.Name)
		}
		s, e := strconv.Unquote(v.Text)
		return constant.MakeString(s), e
	}
	return nil, fmt.Errorf("unsupported type %s", v.Type)
}

func keyOf(expr ast.Expr, get inspection, depth int) (string, error) {
	if depth > 16 {
		return "", errors.New("expression too deep")
	}
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name, nil
	case *ast.ParenExpr:
		return keyOf(e.X, get, depth+1)
	case *ast.SelectorExpr:
		base, err := keyOf(e.X, get, depth+1)
		if err != nil {
			return "", err
		}
		return base + "." + e.Sel.Name, nil
	case *ast.IndexExpr:
		base, err := keyOf(e.X, get, depth+1)
		if err != nil {
			return "", err
		}
		index, err := eval(e.Index, get, depth+1)
		if err != nil {
			return "", err
		}
		if index.Kind() != constant.Int {
			return "", errors.New("index must be an integer")
		}
		return base + "[" + index.ExactString() + "]", nil
	}
	return "", errInvalidExpression
}

var errInvalidExpression = errors.New("expected a read-only scalar expression")

func eval(expr ast.Expr, get inspection, depth int) (constant.Value, error) {
	if depth > 16 {
		return nil, errors.New("expression too deep")
	}
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return eval(e.X, get, depth+1)
	case *ast.Ident:
		if e.Name == "true" || e.Name == "false" {
			return constant.MakeBool(e.Name == "true"), nil
		}
		return get.resolve(e.Name)
	case *ast.SelectorExpr, *ast.IndexExpr:
		key, err := keyOf(expr, get, depth)
		if err != nil {
			return nil, err
		}
		return get.resolve(key)
	case *ast.BasicLit:
		if len(e.Value) > 128 {
			return nil, errors.New("literal too long")
		}
		switch e.Kind {
		case token.INT, token.FLOAT, token.STRING:
			return constant.MakeFromLiteral(e.Value, e.Kind, 0), nil
		}
	case *ast.UnaryExpr:
		switch e.Op {
		case token.NOT, token.ADD, token.SUB:
			x, err := eval(e.X, get, depth+1)
			if err != nil {
				return nil, err
			}
			return constant.UnaryOp(e.Op, x, 0), nil
		}
	case *ast.BinaryExpr:
		if e.Op == token.EQL || e.Op == token.NEQ {
			if nilLiteral(e.X) {
				return get.compareNil(e.Y, e.Op, depth)
			}
			if nilLiteral(e.Y) {
				return get.compareNil(e.X, e.Op, depth)
			}
		}
		x, err := eval(e.X, get, depth+1)
		if err != nil {
			return nil, err
		}
		if e.Op == token.LAND && !constant.BoolVal(x) || e.Op == token.LOR && constant.BoolVal(x) {
			return x, nil
		}
		y, err := eval(e.Y, get, depth+1)
		if err != nil {
			return nil, err
		}
		switch e.Op {
		case token.EQL, token.NEQ, token.LSS, token.GTR, token.LEQ, token.GEQ:
			return constant.MakeBool(constant.Compare(x, e.Op, y)), nil
		case token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.LAND, token.LOR:
			op := e.Op
			if (op == token.REM || op == token.QUO) && constant.Sign(y) == 0 {
				return nil, errors.New("division by zero")
			}
			if op == token.QUO && x.Kind() == constant.Int && y.Kind() == constant.Int {
				op = token.QUO_ASSIGN
			}
			return constant.BinaryOp(x, op, y), nil
		}
	}
	return nil, errInvalidExpression
}

func parseExpression(text string) (ast.Expr, error) {
	if len(text) > 256 {
		return nil, errors.New("expression exceeds 256 bytes")
	}
	tree, err := parser.ParseExpr(text)
	if err != nil {
		return nil, err
	}
	valid := true
	ast.Inspect(tree, func(n ast.Node) bool {
		switch n.(type) {
		case nil, *ast.IndexExpr, *ast.Ident, *ast.ParenExpr, *ast.BinaryExpr, *ast.UnaryExpr, *ast.SelectorExpr, *ast.BasicLit:
		default:
			valid = false
		}
		return valid
	})
	if !valid {
		return nil, errInvalidExpression
	}
	return tree, nil
}

func evaluate(tree ast.Expr, x inspection) (v constant.Value, err error) {
	defer func() {
		if recover() != nil {
			v, err = nil, errInvalidExpression
		}
	}()
	v, err = eval(tree, x, 0)
	if err == nil && v.Kind() == constant.Unknown {
		return nil, errInvalidExpression
	}
	return v, err
}

// A bare path can display a composite value. Arithmetic still requires scalar operands.
func (x inspection) display(text string, target *WatchTarget) (out string, err error) {
	tree, err := parseExpression(text)
	if err != nil {
		return "", err
	}
	defer func() {
		if recover() != nil {
			out, err = "", errInvalidExpression
		}
	}()
	if key, e := keyOf(tree, x, 0); e == nil && key != "true" && key != "false" {
		v, e := x.variable(key)
		if e != nil {
			return "", e
		}
		if v.IsAssetReference() && x.m != nil {
			if id, ok := x.m.InspectAsset(x.frame, x.pc, key); ok && !id.IsZero() {
				if target != nil {
					*target = WatchTarget{Path: key, Asset: true}
				}
				return v.Type + " · " + id.String(), nil
			}
		}
		if v.IsNodeReference() && v.Text != "nil" && x.m != nil {
			if id, live := x.m.InspectNode(x.frame, x.pc, key); live {
				if target != nil {
					*target = WatchTarget{Path: key}
				}
				return v.Type + " · " + id.String(), nil
			}
			return v.Type + " · <unavailable>", nil
		}
		switch v.Type {
		case "bool", "string", "int", "float":
			value, e := scalar(v)
			if e != nil {
				return "", e
			}
			return value.String(), nil
		}
		return v.Text, nil
	}
	v, err := evaluate(tree, x)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

type watchKey struct {
	frame int
	expr  string
}

// WatchTarget identifies the evaluated path in the suspended frame, including resolved indices.
type WatchTarget struct {
	Path  string
	Asset bool
}

type watchValue struct {
	target WatchTarget
	text   string
	err    error
}

func (s *Session) Watch(id uint64, frame int, expr string) (string, error) {
	v := s.watch(id, frame, expr)
	return v.text, v.err
}

func (s *Session) WatchReference(id uint64, frame int, expr string) (WatchTarget, bool) {
	v := s.watch(id, frame, expr)
	return v.target, v.err == nil && v.target.Path != ""
}

// Cache only observations of one frozen stack. Resume invalidates every entry before control returns to the VM.
func (s *Session) watch(id uint64, frame int, expr string) watchValue {
	if !s.Waiting() || s.current.ID != id || s.current.Generation != s.Generation || frame < 0 || frame >= len(s.current.Stack) {
		return watchValue{err: errors.New("stale stop or frame")}
	}
	stop := s.current
	key := watchKey{frame, expr}
	if old, ok := stop.watched[key]; ok {
		return old
	}
	f := stop.Stack[frame]
	var v watchValue
	v.text, v.err = (inspection{s.machine, frame, f.PC, f.Variables}).display(expr, &v.target)
	if len(expr) <= 256 && len(stop.watched) < 128 && len(v.text) < 4096 {
		if stop.watched == nil {
			stop.watched = make(map[watchKey]watchValue)
		}
		stop.watched[key] = v
	}
	return v
}

func (s *Session) match(b *Breakpoint, m *vm.Machine, pc int) (bool, error) {
	if b.Condition == "" && b.Log == "" {
		return true, nil
	}
	vars := inspection{m, 0, pc, m.Variables(0, pc)}
	if b.Condition != "" {
		tree, err := parseExpression(b.Condition)
		if err != nil {
			return false, err
		}
		v, err := evaluate(tree, vars)
		if err != nil {
			return false, err
		}
		if v.Kind() != constant.Bool {
			return false, errors.New("condition must be boolean")
		}
		if !constant.BoolVal(v) {
			return false, nil
		}
	}
	if b.Log != "" {
		if s.logs >= 32 {
			s.Dropped++
			return false, nil
		}
		var line strings.Builder
		for rest := b.Log; rest != ""; {
			before, after, found := strings.Cut(rest, "{")
			line.WriteString(before)
			if !found {
				break
			}
			expr, tail, ok := strings.Cut(after, "}")
			if !ok {
				return false, errors.New("missing } in logpoint")
			}
			v, err := vars.display(expr, nil)
			if err != nil {
				return false, err
			}
			line.WriteString(v)
			rest = tail
			if line.Len() > 1024 {
				return false, errors.New("logpoint exceeds limit")
			}
		}
		if len(s.Log) >= 128 {
			s.Log = s.Log[1:]
			s.Dropped++
		}
		if line.Len() > 1024 {
			return false, errors.New("logpoint exceeds limit")
		}
		s.Log = append(s.Log, line.String())
		if s.OnLog != nil {
			s.OnLog(b.Position, line.String())
		}
		s.logs++
		return false, nil
	}
	return true, nil
}

func (s *Session) inspectable(id uint64, frame int) bool {
	return s.Waiting() && s.current.ID == id && s.current.Generation == s.Generation && frame >= 0 && frame < len(s.current.Stack) && s.machine != nil
}

// Asset gives the stable ID, or an empty string for a valid nil reference.
func (s *Session) Asset(id uint64, frame int, path string) (string, bool) {
	if !s.inspectable(id, frame) {
		return "", false
	}
	target, ok := s.machine.InspectAsset(frame, s.current.Stack[frame].PC, path)
	if !ok || target.IsZero() {
		return "", ok
	}
	return target.String(), true
}

func (s *Session) FrameScript(id uint64, frame int) string {
	if !s.inspectable(id, frame) {
		return ""
	}
	return s.machine.FrameScript(frame)
}

func (s *Session) Reference(id uint64, frame int, path string) (string, bool) {
	if !s.inspectable(id, frame) {
		return "", false
	}
	node, ok := s.machine.InspectNode(frame, s.current.Stack[frame].PC, path)
	if !ok {
		return "", false
	}
	return node.String(), true
}

func (s *Session) Children(id uint64, frame int, name string, offset, count int) ([]Variable, error) {
	if !s.inspectable(id, frame) {
		return nil, errors.New("stale stop or frame")
	}
	return s.machine.Inspect(frame, s.current.Stack[frame].PC, name, offset, count)
}
