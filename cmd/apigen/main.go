// apigen derives one OpenAPI contract from the explicit HTTP method registry,
// then renders the TypeScript client from that contract's schemas.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/httpapi"
	"github.com/sadbody123/pagedrill/internal/learningpack"
)

type schema = map[string]any

var definitions = map[string]schema{}

func typeSchema(t reflect.Type) schema {
	if t.Kind() == reflect.Pointer {
		return schema{"anyOf": []schema{typeSchema(t.Elem()), {"type": "null"}}}
	}
	switch t.Kind() {
	case reflect.String:
		return schema{"type": "string"}
	case reflect.Bool:
		return schema{"type": "boolean"}
	case reflect.Int, reflect.Int64, reflect.Int32, reflect.Uint, reflect.Uint64:
		return schema{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return schema{"type": "number"}
	case reflect.Interface:
		return schema{}
	case reflect.Slice, reflect.Array:
		return schema{"type": []string{"array", "null"}, "items": typeSchema(t.Elem())}
	case reflect.Map:
		return schema{"type": []string{"object", "null"}, "additionalProperties": typeSchema(t.Elem())}
	case reflect.Struct:
		if t.PkgPath() == "time" && t.Name() == "Time" {
			return schema{"type": "string", "format": "date-time"}
		}
		parts := strings.Split(t.PkgPath(), "/")
		name := parts[len(parts)-1] + t.Name()
		if name == "" {
			name = "ApplicationError"
		}
		if _, ok := definitions[name]; !ok {
			definitions[name] = schema{}
			props := map[string]schema{}
			required := []string{}
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if !f.IsExported() {
					continue
				}
				tag := strings.Split(f.Tag.Get("json"), ",")
				if tag[0] == "-" {
					continue
				}
				key := tag[0]
				if key == "" {
					key = f.Name
				}
				props[key] = typeSchema(f.Type)
				if !strings.Contains(f.Tag.Get("json"), "omitempty") {
					required = append(required, key)
				}
			}
			definitions[name] = schema{"type": "object", "properties": props, "required": required, "additionalProperties": false}
		}
		return schema{"$ref": "#/components/schemas/" + name}
	}
	panic("unsupported contract type " + t.String())
}
func ts(s schema) string {
	if ref, ok := s["$ref"].(string); ok {
		return strings.TrimPrefix(ref, "#/components/schemas/")
	}
	if all, ok := s["anyOf"].([]schema); ok {
		parts := []string{}
		for _, v := range all {
			parts = append(parts, ts(v))
		}
		return strings.Join(parts, " | ")
	}
	if types, ok := s["type"].([]string); ok {
		a := schema{}
		for k, v := range s {
			a[k] = v
		}
		a["type"] = types[0]
		return ts(a) + " | null"
	}
	switch s["type"] {
	case "string":
		return "string"
	case "boolean":
		return "boolean"
	case "number", "integer":
		return "number"
	case "null":
		return "null"
	case "array":
		return "Array<" + ts(s["items"].(schema)) + ">"
	case "object":
		if props, ok := s["properties"].(map[string]schema); ok {
			fields := []string{}
			required := map[string]bool{}
			for _, k := range s["required"].([]string) {
				required[k] = true
			}
			for _, k := range keys(props) {
				suffix := "?"
				if required[k] {
					suffix = ""
				}
				fields = append(fields, fmt.Sprintf("%q%s: %s", k, suffix, ts(props[k])))
			}
			return "{ " + strings.Join(fields, "; ") + " }"
		}
		if a, ok := s["additionalProperties"].(schema); ok {
			return "Record<string, " + ts(a) + ">"
		}
		return "Record<string, unknown>"
	default:
		return "unknown"
	}
}
func keys[T any](m map[string]T) []string {
	k := []string{}
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}
func main() {
	s := &httpapi.Server{Core: &appcore.Core{}, Packs: &learningpack.Service{}}
	paths := map[string]any{}
	argsByName := map[string][]schema{}
	returns := map[string]schema{}
	for _, name := range keys(s.Methods()) {
		t := reflect.TypeOf(s.Methods()[name])
		args := []schema{}
		for i := 0; i < t.NumIn(); i++ {
			if t.In(i) != reflect.TypeFor[context.Context]() {
				args = append(args, typeSchema(t.In(i)))
			}
		}
		result := schema{"type": "null"}
		for i := 0; i < t.NumOut(); i++ {
			if !t.Out(i).Implements(reflect.TypeFor[error]()) {
				result = typeSchema(t.Out(i))
			}
		}
		argsByName[name] = args
		returns[name] = result
		paths["/api/rpc/"+name] = schema{"post": schema{"operationId": name, "security": []schema{{"session": []string{}, "csrf": []string{}}}, "requestBody": schema{"required": true, "content": schema{"application/json": schema{"schema": schema{"type": "object", "required": []string{"args"}, "properties": schema{"args": schema{"type": "array", "prefixItems": args, "minItems": len(args), "maxItems": len(args)}}}}}}, "responses": schema{"200": schema{"description": "Result", "content": schema{"application/json": schema{"schema": result}}}, "400": schema{"description": "Application error", "content": schema{"application/json": schema{"schema": typeSchema(reflect.TypeFor[domain.AppError]())}}}}}}
	}
	// Binary transfers and SSE use the same session, but are not JSON RPC.
	for _, path := range []string{"/api/packages/export/{id}", "/api/courses/export/{id}", "/api/progress/export/{id}", "/api/documents/{id}", "/api/pptx/{id}", "/api/jobs/{id}"} {
		paths[path] = schema{"get": schema{"parameters": []schema{{"name": "id", "in": "path", "required": true, "schema": schema{"type": "string"}}}, "security": []schema{{"session": []string{}}}, "responses": schema{"200": schema{"description": "Download or job status"}}}}
	}
	paths["/api/session"] = schema{"get": schema{"responses": schema{"200": schema{"description": "Same-origin session cookie and CSRF token"}}}}
	paths["/api/events"] = schema{"get": schema{"security": []schema{{"session": []string{}}}, "responses": schema{"200": schema{"description": "SSE job.progress/completed/failed/cancelled", "content": schema{"text/event-stream": schema{"schema": schema{"type": "string"}}}}}}}
	paths["/api/upload"] = schema{"post": schema{"security": []schema{{"session": []string{}, "csrf": []string{}}}, "requestBody": schema{"required": true, "content": schema{"multipart/form-data": schema{"schema": schema{"type": "object", "required": []string{"files"}, "properties": schema{"files": schema{"type": "array", "minItems": 1, "maxItems": 50, "items": schema{"type": "string", "format": "binary"}}}}}}}, "responses": schema{"200": schema{"description": "Opaque upload identifiers", "content": schema{"application/json": schema{"schema": schema{"type": "array", "items": schema{"type": "string"}}}}}}}}
	paths["/api/packages/import"] = schema{"post": schema{"security": []schema{{"session": []string{}, "csrf": []string{}}}, "requestBody": schema{"required": true, "description": "Raw ZIP or JSON, at most 8 MiB", "content": schema{"application/zip": schema{"schema": schema{"type": "string", "format": "binary"}}, "application/json": schema{"schema": typeSchema(reflect.TypeFor[learningpack.Package]())}}}, "responses": schema{"200": schema{"description": "Imported package", "content": schema{"application/json": schema{"schema": typeSchema(reflect.TypeFor[learningpack.Summary]())}}}}}}
	contract := schema{"openapi": "3.1.0", "info": schema{"title": "Course learning local API", "version": "1.0.0"}, "paths": paths, "components": schema{"schemas": definitions, "securitySchemes": schema{"session": schema{"type": "apiKey", "in": "cookie", "name": "cg_session"}, "csrf": schema{"type": "apiKey", "in": "header", "name": "X-CSRF-Token"}}}}
	b, err := json.MarshalIndent(contract, "", "  ")
	must(err)
	must(os.WriteFile("docs/openapi.json", append(b, '\n'), 0644))
	var out strings.Builder
	out.WriteString("// Generated by go run ./cmd/apigen from docs/openapi.json schemas. Do not edit.\n")
	for _, name := range keys(definitions) {
		fmt.Fprintf(&out, "export type %s = %s;\n", name, ts(definitions[name]))
	}
	out.WriteString("export interface Operations {\n")
	for _, name := range keys(argsByName) {
		args := []string{}
		for _, a := range argsByName[name] {
			args = append(args, ts(a))
		}
		fmt.Fprintf(&out, "  %s: {args: [%s]; result: %s};\n", name, strings.Join(args, ", "), ts(returns[name]))
	}
	out.WriteString("}\n")
	out.WriteString(`
let session: Promise<string> | undefined;
export function sessionToken(): Promise<string> {
  if (!session) session = fetch('/api/session', {credentials:'same-origin'}).then(async r => {
    if (!r.ok) throw new Error('本地服务未连接，请启动 serve 后打开服务地址');
    const value = await r.json(); if (!value.token) throw new Error('本地服务返回了无效会话'); return value.token as string;
  }).catch(e => {session=undefined;throw e});
  return session;
}
export async function request(path:string, init:RequestInit = {}): Promise<Response> {
  const token=await sessionToken();
  const send=()=>fetch(path,{...init,credentials:'same-origin',headers:{...init.headers,'X-CSRF-Token':token}});
  let response=await send();
  if (response.status===401 || response.status===403) {session=undefined;const next=await sessionToken();response=await fetch(path,{...init,credentials:'same-origin',headers:{...init.headers,'X-CSRF-Token':next}})}
  if(!response.ok){const message=await response.text();let detail: {message?:string}={};try{detail=JSON.parse(message)}catch{/* plain HTTP errors */}throw Object.assign(new Error(detail.message || message || '请求失败'),detail)}
  return response;
}
export async function rpc<K extends keyof Operations>(name:K,...args:Operations[K]['args']):Promise<Operations[K]['result']> {
  const r=await request('/api/rpc/'+name,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({args})});return r.json();
}
`)
	must(os.WriteFile("frontend/src/api/generated.ts", []byte(out.String()), 0644))
}
func must(err error) {
	if err != nil {
		panic(err)
	}
}
