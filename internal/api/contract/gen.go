package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
)

// names overrides Go type names that would be unclear or collide in a
// flat namespace.
var names = map[reflect.Type]string{
	reflect.TypeFor[terminal.Info]():          "TerminalInfo",
	reflect.TypeFor[store.Event]():            "EventRow",
	reflect.TypeFor[bus.Event]():              "Event",
	reflect.TypeFor[harness.Finding]():        "InstructionFinding",
	reflect.TypeFor[attention.OptionsView]():  "SessionOptions",
	reflect.TypeFor[attention.CommandsView](): "SessionCommands",
	reflect.TypeFor[acp.Command]():            "AgentCommand",
	reflect.TypeFor[acp.Cost]():               "AgentCost",
}

var (
	rawMessage = reflect.TypeFor[json.RawMessage]()
	anyType    = reflect.TypeFor[Any]()
	emptyType  = reflect.TypeFor[Empty]()
	marshaler  = reflect.TypeFor[json.Marshaler]()
)

// field is one JSON member of a struct.
type field struct {
	JSON      string
	Type      reflect.Type
	OmitEmpty bool
}

// model is every named struct the contract reaches, with its fields.
type model struct {
	types  []reflect.Type // sorted by name
	name   map[reflect.Type]string
	fields map[reflect.Type][]field
}

func build() (*model, error) {
	m := &model{name: map[reflect.Type]string{}, fields: map[reflect.Type][]field{}}
	var roots []any
	for _, x := range Methods {
		roots = append(roots, x.Params, x.Result)
	}
	for _, n := range Notifications {
		roots = append(roots, n.Params)
	}
	for _, e := range Events {
		roots = append(roots, e.Data)
	}
	byName := map[string]reflect.Type{}
	var visit func(t reflect.Type) error
	visit = func(t reflect.Type) error {
		switch {
		case t == rawMessage || t == anyType:
			return nil
		case t.Implements(marshaler) || reflect.PointerTo(t).Implements(marshaler):
			return fmt.Errorf("%s has its own JSON encoding; describe it by hand", t)
		}
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			return visit(t.Elem())
		case reflect.Map:
			if t.Key().Kind() != reflect.String {
				return fmt.Errorf("%s: map keys must be strings", t)
			}
			return visit(t.Elem())
		case reflect.Struct:
			if _, ok := m.fields[t]; ok {
				return nil
			}
			name := names[t]
			if name == "" {
				name = t.Name()
			}
			if name == "" {
				return fmt.Errorf("anonymous struct %s: give it a name", t)
			}
			if other, ok := byName[name]; ok {
				return fmt.Errorf("%s and %s are both called %s: add one to contract.names", t, other, name)
			}
			byName[name] = t
			m.name[t] = name
			fs, err := fieldsOf(t)
			if err != nil {
				return err
			}
			m.fields[t] = fs
			m.types = append(m.types, t)
			for _, f := range fs {
				if err := visit(f.Type); err != nil {
					return fmt.Errorf("%s.%s: %w", name, f.JSON, err)
				}
			}
		case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Float64, reflect.Interface:
		default:
			return fmt.Errorf("unsupported type %s", t)
		}
		return nil
	}
	for _, r := range roots {
		if r == nil {
			continue
		}
		if err := visit(reflect.TypeOf(r)); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(m.types, func(a, b reflect.Type) int { return strings.Compare(m.name[a], m.name[b]) })
	return m, nil
}

// fieldsOf lists the JSON members of t as encoding/json writes them:
// embedded structs without a tag are flattened, "-" is skipped.
func fieldsOf(t reflect.Type) ([]field, error) {
	var out []field
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" || (!f.IsExported() && !f.Anonymous) {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			inner, err := fieldsOf(f.Type)
			if err != nil {
				return nil, err
			}
			out = append(out, inner...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		if strings.Contains(opts, "string") {
			return nil, fmt.Errorf("%s.%s: the ,string option is not supported", t, f.Name)
		}
		out = append(out, field{JSON: name, Type: f.Type, OmitEmpty: strings.Contains(opts, "omitempty")})
	}
	return out, nil
}

// ---- JSON Schema ----

// Schema returns api/schema.json: a JSON Schema (draft 2020-12) whose $defs
// hold every type, plus the methods, notifications and events that use
// them.
func Schema() ([]byte, error) {
	m, err := build()
	if err != nil {
		return nil, err
	}
	defs := map[string]any{}
	for _, t := range m.types {
		if t == emptyType {
			continue // {"type": "object"} inline
		}
		props := map[string]any{}
		required := []string{}
		for _, f := range m.fields[t] {
			props[f.JSON] = m.schema(f.Type)
			if !f.OmitEmpty {
				required = append(required, f.JSON)
			}
		}
		defs[m.name[t]] = map[string]any{"type": "object", "properties": props, "required": required}
	}
	methods := map[string]any{}
	for _, x := range Methods {
		var params any
		if x.Params != nil {
			params = m.schema(reflect.TypeOf(x.Params))
		}
		methods[x.Name] = map[string]any{"params": params, "result": m.schema(reflect.TypeOf(x.Result))}
	}
	notes := map[string]any{}
	for _, n := range Notifications {
		notes[n.Name] = m.schema(reflect.TypeOf(n.Params))
	}
	events := map[string]any{}
	for _, e := range Events {
		var data any
		if e.Data != nil {
			data = m.schema(reflect.TypeOf(e.Data))
		}
		events[e.Name] = map[string]any{"data": data, "description": e.Doc}
	}
	consts := map[string]any{}
	for _, g := range Constants {
		vals := map[string]string{}
		for _, c := range g.Values {
			vals[c.Name] = c.Value
		}
		consts[g.Group] = vals
	}
	codes := map[string]any{}
	for _, c := range ErrorCodes {
		codes[c.Name] = map[string]any{"code": c.Code, "description": c.Doc}
	}
	doc := map[string]any{
		"errorCodes":    codes,
		"$schema":       "https://json-schema.org/draft/2020-12/schema",
		"title":         "sulky daemon API",
		"description":   "JSON-RPC 2.0 as NDJSON over $SULKY_HOME/run/sulky.sock. Generated from internal/api by `make api`; do not edit.",
		"x-api-version": api.Version,
		"methods":       methods,
		"notifications": notes,
		"events":        events,
		"constants":     consts,
		"$defs":         defs,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	err = enc.Encode(doc) // maps are written with sorted keys: a stable file
	return buf.Bytes(), err
}

func (m *model) schema(t reflect.Type) any {
	nullable := func(s map[string]any, kind string) map[string]any {
		s["type"] = []string{kind, "null"} // Go writes nil slices and maps as null
		return s
	}
	switch {
	case t == rawMessage || t == anyType || t.Kind() == reflect.Interface:
		return map[string]any{}
	case t == emptyType:
		return map[string]any{"type": "object"}
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		return map[string]any{"type": "string", "contentEncoding": "base64"}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return map[string]any{"anyOf": []any{m.schema(t.Elem()), map[string]any{"type": "null"}}}
	case reflect.Slice, reflect.Array:
		return nullable(map[string]any{"items": m.schema(t.Elem())}, "array")
	case reflect.Map:
		return nullable(map[string]any{"additionalProperties": m.schema(t.Elem())}, "object")
	case reflect.Struct:
		return map[string]any{"$ref": "#/$defs/" + m.name[t]}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Float64:
		return map[string]any{"type": "number"}
	default:
		return map[string]any{"type": "integer"}
	}
}

// ---- Swift ----

// Swift returns api/swift/SulkyAPI.swift: a Codable struct per type, the
// methods with their parameter and result types, notification and event
// names, and the constants. A member Go leaves out (omitempty) or writes as
// null (a nil slice or map) decodes to its zero value, so only pointers
// become optionals.
func Swift() ([]byte, error) {
	m, err := build()
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("// Generated from internal/api by `make api` (internal/api/contract). Do not edit.\n")
	w("// The sulky daemon API: JSON-RPC 2.0 as NDJSON over $SULKY_HOME/run/sulky.sock.\n\n")
	w("import Foundation\n\n")
	w("public enum SulkyAPI {\n"+
		"    /// api.Version: additions keep it, removals and changed meanings bump it.\n"+
		"    public static let version = %d\n"+
		"    /// api.MinDaemonVersion: the oldest daemon API this client works with.\n"+
		"    /// A daemon is compatible when its api is at least this and its api_min\n"+
		"    /// (its api when absent) at most `version` (APIRange.compatible).\n"+
		"    public static let minDaemonVersion = %d\n}\n\n", api.Version, api.MinDaemonVersion)
	w("%s\n", swiftPrelude)

	for _, t := range m.types {
		if t == emptyType {
			continue // in the prelude
		}
		name := m.name[t]
		fs := m.fields[t]
		w("public struct %s: Codable, Sendable, Equatable {\n", name)
		for _, f := range fs {
			w("    public var %s: %s\n", swiftIdent(f.JSON), m.swiftType(f.Type))
		}
		if len(fs) > 0 {
			var params, assigns []string
			for _, f := range fs {
				id := swiftIdent(f.JSON)
				params = append(params, fmt.Sprintf("%s: %s = %s", id, m.swiftType(f.Type), m.swiftZero(f.Type)))
				assigns = append(assigns, fmt.Sprintf("        self.%s = %s\n", id, id))
			}
			w("\n    public init(%s) {\n%s    }\n", strings.Join(params, ", "), strings.Join(assigns, ""))
			w("\n    enum CodingKeys: String, CodingKey {\n")
			for _, f := range fs {
				if id := swiftIdent(f.JSON); strings.Trim(id, "`") == f.JSON {
					w("        case %s\n", id)
				} else {
					w("        case %s = %q\n", id, f.JSON)
				}
			}
			w("    }\n")
			w("\n    public init(from decoder: Decoder) throws {\n        let c = try decoder.container(keyedBy: CodingKeys.self)\n")
			for _, f := range fs {
				id := swiftIdent(f.JSON)
				if f.Type.Kind() == reflect.Pointer {
					w("        %s = try c.decodeIfPresent(%s.self, forKey: .%s)\n", id, m.swiftType(f.Type.Elem()), id)
				} else {
					w("        %s = try c.decodeIfPresent(%s.self, forKey: .%s) ?? %s\n", id, m.swiftType(f.Type), id, m.swiftZero(f.Type))
				}
			}
			w("    }\n")
		} else {
			w("    public init() {}\n")
		}
		w("}\n\n")
	}

	w("/// A method with its parameter and result types: `try await client.call(SulkyMethods.status)`.\n")
	w("public struct SulkyMethod<Params: Encodable & Sendable, Result: Decodable & Sendable>: Sendable {\n    public let name: String\n    public init(_ name: String) { self.name = name }\n}\n\n")
	w("public enum SulkyMethods {\n")
	for _, x := range Methods {
		params := "Empty"
		if x.Params != nil {
			params = m.swiftType(reflect.TypeOf(x.Params))
		}
		w("    public static let %s = SulkyMethod<%s, %s>(%q)\n", camel(strings.ReplaceAll(x.Name, ".", "_")), params, m.swiftType(reflect.TypeOf(x.Result)), x.Name)
	}
	w("}\n\n")

	w("/// Messages the daemon sends without being asked, with their params type.\n")
	w("public enum SulkyNotification {\n")
	for _, n := range Notifications {
		w("    public static let %s = %q // %s\n", camel(strings.ReplaceAll(n.Name, ".", "_")), n.Name, m.swiftType(reflect.TypeOf(n.Params)))
	}
	w("}\n\n")

	w("/// Event.type values. Decode Event.data with `decodeData(as:)` into the type named here.\n")
	w("public enum EventType {\n")
	for _, e := range Events {
		data := "no data"
		if e.Data != nil {
			data = m.swiftType(reflect.TypeOf(e.Data))
		}
		w("    /// %s – data: %s\n    public static let %s = %q\n", e.Doc, data, camel(strings.NewReplacer(".", "_").Replace(e.Name)), e.Name)
	}
	w("}\n")

	w("\n/// Every JSON-RPC error code of the daemon, its own and the standard ones.\npublic enum ErrorCode {\n")
	for _, c := range ErrorCodes {
		w("    /// %s\n    public static let %s = %d\n", c.Doc, c.Name, c.Code)
	}
	w("}\n")
	for _, g := range Constants {
		w("\n/// %s\npublic enum %s {\n", g.Doc, g.Group)
		for _, c := range g.Values {
			w("    public static let %s = %q\n", swiftIdent(c.Name), c.Value)
		}
		w("}\n")
	}
	return []byte(b.String()), nil
}

func (m *model) swiftType(t reflect.Type) string {
	switch {
	case t == rawMessage || t == anyType || t.Kind() == reflect.Interface:
		return "JSONValue"
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		return "Data"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return m.swiftType(t.Elem()) + "?"
	case reflect.Slice, reflect.Array:
		return "[" + m.swiftType(t.Elem()) + "]"
	case reflect.Map:
		return "[String: " + m.swiftType(t.Elem()) + "]"
	case reflect.Struct:
		return m.name[t]
	case reflect.String:
		return "String"
	case reflect.Bool:
		return "Bool"
	case reflect.Float64:
		return "Double"
	case reflect.Uint8:
		return "UInt8"
	case reflect.Uint16:
		return "UInt16"
	case reflect.Uint32:
		return "UInt32"
	default:
		return "Int"
	}
}

func (m *model) swiftZero(t reflect.Type) string {
	switch {
	case t == rawMessage || t == anyType || t.Kind() == reflect.Interface:
		return ".null"
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		return "Data()"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return "nil"
	case reflect.Slice, reflect.Array:
		return "[]"
	case reflect.Map:
		return "[:]"
	case reflect.Struct:
		return m.name[t] + "()"
	case reflect.String:
		return `""`
	case reflect.Bool:
		return "false"
	default:
		return "0"
	}
}

// camel turns snake_case into lowerCamelCase.
func camel(s string) string {
	parts := strings.Split(s, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

var swiftKeywords = map[string]bool{
	"associatedtype": true, "class": true, "deinit": true, "enum": true, "extension": true, "fileprivate": true,
	"func": true, "import": true, "init": true, "inout": true, "internal": true, "let": true, "open": true,
	"operator": true, "private": true, "protocol": true, "public": true, "rethrows": true, "static": true,
	"struct": true, "subscript": true, "typealias": true, "var": true, "break": true, "case": true, "catch": true,
	"continue": true, "default": true, "defer": true, "do": true, "else": true, "fallthrough": true, "for": true,
	"guard": true, "if": true, "in": true, "repeat": true, "return": true, "switch": true, "throw": true,
	"where": true, "while": true, "as": true, "false": true, "is": true, "nil": true, "self": true, "Self": true,
	"super": true, "throws": true, "true": true, "try": true, "Type": true,
}

func swiftIdent(json string) string {
	id := camel(json)
	if swiftKeywords[id] {
		return "`" + id + "`"
	}
	return id
}

const swiftPrelude = `/// Parameters of a method that takes none, or a result without content.
public struct Empty: Codable, Sendable, Equatable {
    public init() {}
}

/// JSON whose shape the contract leaves open (Event.data, raw frames).
public enum JSONValue: Codable, Sendable, Equatable, Hashable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() {
            self = .null
        } else if let v = try? c.decode(Bool.self) {
            self = .bool(v)
        } else if let v = try? c.decode(Double.self) {
            self = .number(v)
        } else if let v = try? c.decode(String.self) {
            self = .string(v)
        } else if let v = try? c.decode([JSONValue].self) {
            self = .array(v)
        } else {
            self = .object(try c.decode([String: JSONValue].self))
        }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let v): try c.encode(v)
        case .number(let v): try c.encode(v)
        case .string(let v): try c.encode(v)
        case .array(let v): try c.encode(v)
        case .object(let v): try c.encode(v)
        }
    }
}

extension Event {
    /// Decodes data into the type EventType names for this event's type.
    public func decodeData<T: Decodable>(as type: T.Type) throws -> T {
        try JSONDecoder().decode(T.self, from: JSONEncoder().encode(data))
    }
}
`
