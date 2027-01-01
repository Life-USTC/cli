package root

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	openapiTypes "github.com/oapi-codegen/runtime/types"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/output"
	coreportal "github.com/Life-USTC/client-core/school/portal"
)

// outputSpec describes the unfiltered JSON emitted by a command. items marks
// the main list inside an envelope for --json field projection. Alternatives
// capture commands whose return shape varies with the server version.
type outputSpec struct {
	model        reflect.Type
	items        string
	alternatives []reflect.Type
	adjust       func(*jsonschema.Schema)
}

func outputOf[T any](items string) outputSpec {
	return outputSpec{model: reflect.TypeFor[T](), items: items}
}

// Keep the command adapters and their field metadata in step without copying
// field names from Server models. Some adapters emit a field of the model.
func modelField[T any](name string) outputSpec {
	field, ok := reflect.TypeFor[T]().FieldByName(name)
	if !ok {
		panic("unknown model field " + name)
	}
	return outputSpec{model: field.Type}
}

func commandOutputSpec(cmd *cobra.Command) (outputSpec, bool) {
	path := strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
	model, ok := commandOutputSpecs[path]
	return model, ok
}

func registerOutputMetadata(root *cobra.Command) {
	for path, spec := range commandOutputSpecs {
		cmd := findCommand(root, strings.Fields(path)...)
		if cmd == nil {
			continue
		}
		if cmd.Annotations == nil {
			cmd.Annotations = make(map[string]string)
		}
		metadata := cmd.Annotations
		model := dereference(spec.model)
		if model.Kind() == reflect.Slice || model.Kind() == reflect.Array {
			metadata["jsonArray"] = "true"
			model = model.Elem()
		}
		metadata["jsonFields"] = strings.Join(properties(model), ",")
		if spec.items != "" {
			list := propertyType(spec.model, spec.items)
			if list != nil && (list.Kind() == reflect.Array || list.Kind() == reflect.Slice) {
				metadata["jsonItems"] = spec.items
				metadata["jsonItemFields"] = strings.Join(properties(list.Elem()), ",")
			}
		}
		if spec.adjust != nil {
			spec.registerAdjustedFields(metadata)
		}
		// The separated --json FIELDS form is only safe on commands that
		// cannot otherwise consume that argument.
		if cmd.RunE != nil && cmd.Args != nil && (cmd.Use == cmd.Name() || cmd.Use == cmd.Name()+" [command]") {
			metadata["json-fields-argument"] = "true"
		}
	}
}

// Adapters can normalize fields or add values absent from their source model.
func (s outputSpec) registerAdjustedFields(metadata map[string]string) {
	schema, err := s.schema()
	if err != nil {
		// Keep the reflected field names available if schema generation fails.
		return
	}
	if len(schema.AnyOf) > 0 {
		schema = schema.AnyOf[0]
	}
	fields := schema.Properties
	if schema.Items != nil {
		fields = schema.Items.Properties
	}
	metadata["jsonFields"] = strings.Join(slices.Sorted(maps.Keys(fields)), ",")
	if s.items != "" {
		list := schema
		for name := range strings.SplitSeq(s.items, ".") {
			list = list.Properties[name]
			if list == nil {
				return
			}
		}
		if list.Items != nil {
			metadata["jsonItemFields"] = strings.Join(slices.Sorted(maps.Keys(list.Items.Properties)), ",")
		}
	}
}

func dereference(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

func eachJSONProperty(model reflect.Type, visit func(string, reflect.Type)) {
	model = dereference(model)
	if model.Kind() != reflect.Struct {
		return
	}
	for field := range model.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		// JSON promotes exported fields from embedded structs, including
		// an unexported embedded type.
		if name == "" && field.Anonymous && dereference(field.Type).Kind() == reflect.Struct {
			eachJSONProperty(field.Type, visit)
			continue
		}
		if !field.IsExported() {
			continue
		}
		if name == "" {
			name = field.Name
		}
		visit(name, field.Type)
	}
}

func properties(model reflect.Type) []string {
	var names []string
	eachJSONProperty(model, func(name string, _ reflect.Type) {
		names = append(names, name)
	})
	return names
}

func propertyType(model reflect.Type, path string) reflect.Type {
	for part := range strings.SplitSeq(path, ".") {
		var field reflect.Type
		eachJSONProperty(model, func(name string, t reflect.Type) {
			if name == part {
				field = t
			}
		})
		if field == nil {
			return nil
		}
		model = dereference(field)
	}
	return model
}

func newCmdSchema() *cobra.Command {
	return &cobra.Command{
		Use:     "schema <command> [subcommand...]",
		Short:   "Show the JSON output schema for a command",
		Long:    "Show the unfiltered output shape of a supported command offline. Use command help for flags and examples.",
		Example: "  life-ustc schema workspace todo list --jq '.properties.todos.items.properties'",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := findCommand(cmd.Root(), args...)
			if target == nil || target.Hidden {
				return fmt.Errorf("unknown command. Use 'life-ustc help tree' to find a command")
			}
			schema, err := commandSchema(target)
			if err != nil {
				return err
			}
			schema.Title = target.CommandPath()
			schema.Schema = "https://json-schema.org/draft/2020-12/schema"
			return output.JSONTo(cmd.OutOrStdout(), schema)
		},
		ValidArgsFunction: completeSchemaArgs,
	}
}

func completeSchemaArgs(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	target := findCommand(cmd.Root(), args...)
	if target == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var candidates []string
	for _, child := range target.Commands() {
		if !child.Hidden && strings.HasPrefix(child.Name(), prefix) {
			candidates = append(candidates, child.Name()+"\t"+child.Short)
		}
	}
	return candidates, cobra.ShellCompDirectiveNoFileComp
}

func commandSchema(cmd *cobra.Command) (*jsonschema.Schema, error) {
	if operation := cmd.Annotations["portalOperation"]; operation != "" {
		if op, ok := coreportal.Lookup(operation); ok {
			contract, err := op.Schema()
			return contract.Output, err
		}
	}
	spec, ok := commandOutputSpec(cmd)
	if !ok {
		return nil, fmt.Errorf("%s has no fixed JSON output schema", cmd.CommandPath())
	}
	return spec.schema()
}

func (s outputSpec) schema() (*jsonschema.Schema, error) {
	models := append([]reflect.Type{s.model}, s.alternatives...)
	opts := &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[openapiTypes.Date](): {Type: "string", Format: "date"},
		reflect.TypeFor[json.RawMessage]():   opaqueSchema(),
	}}
	seen := make(map[reflect.Type]bool)
	for _, model := range models {
		allowOpaqueJSON(model, opts.TypeSchemas, seen)
	}
	defs := make(map[string]*jsonschema.Schema)
	for _, item := range recursiveOutputTypes {
		if !seen[item] {
			continue
		}
		opts.TypeSchemas[reflect.SliceOf(item)] = &jsonschema.Schema{
			Types: []string{"array", "null"},
			Items: &jsonschema.Schema{Ref: "#/$defs/" + item.Name()},
		}
	}
	for _, item := range recursiveOutputTypes {
		if !seen[item] {
			continue
		}
		schema, err := jsonschema.ForType(item, opts)
		if err != nil {
			return nil, err
		}
		defs[item.Name()] = schema
	}
	var variants []*jsonschema.Schema
	for _, model := range models {
		schema, err := jsonschema.ForType(model, opts)
		if err != nil {
			return nil, err
		}
		if s.adjust != nil {
			s.adjust(schema)
		}
		variants = append(variants, schema)
	}
	if len(variants) == 1 {
		variants[0].Defs = defs
		return variants[0], nil
	}
	return &jsonschema.Schema{AnyOf: variants, Defs: defs}, nil
}

// The generated OpenAPI union wrappers marshal their raw payload. Introspection
// cannot determine the member types, so document them as open JSON rather than
// presenting the wrapper's unexported Go storage as an empty JSON object.
func allowOpaqueJSON(model reflect.Type, overrides map[reflect.Type]*jsonschema.Schema, seen map[reflect.Type]bool) {
	model = dereference(model)
	if seen[model] {
		return
	}
	seen[model] = true
	if model.Kind() == reflect.Map || model.Kind() == reflect.Slice || model.Kind() == reflect.Array {
		allowOpaqueJSON(model.Elem(), overrides, seen)
	}
	if model.Kind() == reflect.Struct && model.NumField() == 1 {
		if f := model.Field(0); f.Name == "union" && f.Type == reflect.TypeFor[json.RawMessage]() {
			overrides[model] = opaqueSchema()
			return
		}
	}
	eachJSONProperty(model, func(_ string, t reflect.Type) { allowOpaqueJSON(t, overrides, seen) })
}

// Enumerate the JSON value types so nullable Go fields stay unrestricted when
// schema inference combines their overridden type with null.
func opaqueSchema() *jsonschema.Schema {
	return &jsonschema.Schema{Types: []string{"null", "object", "array", "string", "number", "boolean"}}
}
