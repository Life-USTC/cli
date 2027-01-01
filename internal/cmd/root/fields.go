package root

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/spf13/cobra"
)

func jsonFields(cmd *cobra.Command) []string {
	return annotatedFields(cmd, "jsonFields")
}

func jsonItemFields(cmd *cobra.Command) []string {
	return annotatedFields(cmd, "jsonItemFields")
}

func annotatedFields(cmd *cobra.Command, annotation string) []string {
	if names := cmd.Annotations[annotation]; names != "" {
		return strings.Split(names, ",")
	}
	return nil
}

func allFieldsIn(selected, allowed []string) bool {
	for _, field := range selected {
		if !slices.Contains(allowed, field) {
			return false
		}
	}
	return true
}

// Commands that advertise a fixed schema can reject an invalid projection
// before a command touches the network or its credential store.
func validateJSONFields(cmd *cobra.Command, selected []string) error {
	top, items := jsonFields(cmd), jsonItemFields(cmd)
	if len(top) == 0 || allFieldsIn(selected, top) || allFieldsIn(selected, items) {
		return nil
	}
	allowed := fieldCandidates(top, items, nil)
	for _, field := range selected {
		if !slices.Contains(allowed, field) {
			return fmt.Errorf("unknown JSON field %q. Choose from %s", field, strings.Join(allowed, ", "))
		}
	}
	return fmt.Errorf("choose only top-level JSON fields or only fields of %q. Use --jq to combine them", cmd.Annotations["jsonItems"])
}

func fieldCandidates(top, items, selected []string) []string {
	var candidates []string
	if allFieldsIn(selected, top) {
		candidates = append(candidates, top...)
	}
	if allFieldsIn(selected, items) {
		for _, field := range items {
			if !slices.Contains(candidates, field) {
				candidates = append(candidates, field)
			}
		}
	}
	return candidates
}

func completeJSONFields(cmd *cobra.Command, _ []string, word string) ([]string, cobra.ShellCompDirective) {
	prefix := word[:strings.LastIndex(word, ",")+1]
	var selected []string
	if prefix != "" {
		for field := range strings.SplitSeq(strings.TrimSuffix(prefix, ","), ",") {
			selected = append(selected, strings.TrimSpace(field))
		}
	}
	var result []string
	for _, field := range fieldCandidates(jsonFields(cmd), jsonItemFields(cmd), selected) {
		if !slices.Contains(selected, field) && strings.HasPrefix(prefix+field, word) {
			result = append(result, prefix+field)
		}
	}
	return result, cobra.ShellCompDirectiveNoFileComp
}

func completeJQ(cmd *cobra.Command, _ []string, word string) ([]string, cobra.ShellCompDirective) {
	fragment := strings.TrimLeftFunc(word[strings.LastIndex(word, "|")+1:], unicode.IsSpace)
	lead := strings.TrimSuffix(word, fragment)
	if fragment != "" && !strings.HasPrefix(fragment, ".") {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var paths []string
	schema, err := commandSchema(cmd)
	if err == nil {
		paths = jqPaths(schema, schema.Defs, "", fragment, nil)
	}
	if len(paths) == 0 {
		prefix := "."
		if cmd.Annotations["jsonArray"] == "true" {
			prefix = ".[]."
		}
		for _, field := range jsonFields(cmd) {
			if candidate := prefix + field; strings.HasPrefix(candidate, fragment) {
				paths = append(paths, candidate)
			}
		}
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	for i := range paths {
		paths[i] = lead + paths[i]
	}
	return paths, cobra.ShellCompDirectiveNoFileComp
}

// Descend only into the path the user is typing. A short prefix such as "."
// suggests this level's fields without flooding the terminal with descendants.
func jqPaths(schema *jsonschema.Schema, defs map[string]*jsonschema.Schema, base, fragment string, paths []string) []string {
	if name, ok := strings.CutPrefix(schema.Ref, "#/$defs/"); ok && defs[name] != nil {
		schema = defs[name]
	}
	for _, alternatives := range [][]*jsonschema.Schema{schema.AnyOf, schema.OneOf} {
		for _, branch := range alternatives {
			paths = jqPaths(branch, defs, base, fragment, paths)
		}
	}
	if schema.Items != nil {
		paths = jqArrayPaths(schema.Items, defs, base, fragment, paths)
	}
	for name, child := range schema.Properties {
		path := base + "." + name
		if strings.HasPrefix(path, fragment) {
			paths = append(paths, path)
		}
		if strings.HasPrefix(fragment, path+".") || strings.HasPrefix(fragment, path+"[") {
			paths = jqPaths(child, defs, path, fragment, paths)
		}
	}
	return paths
}

func jqArrayPaths(items *jsonschema.Schema, defs map[string]*jsonschema.Schema, base, fragment string, paths []string) []string {
	list := base
	if list == "" {
		list = "."
	}
	bracket := list + "["
	if tail, ok := strings.CutPrefix(fragment, bracket); ok {
		if tail == "" {
			return append(paths, bracket+"]")
		}
		if index, _, complete := strings.Cut(tail, "]"); complete {
			_, invalidIndex := strconv.Atoi(index)
			if index == "" || invalidIndex == nil {
				return jqPaths(items, defs, bracket+index+"]", fragment, paths)
			}
		}
	}
	if base == "" && strings.HasPrefix(bracket, fragment) {
		return jqPaths(items, defs, bracket+"]", fragment, paths)
	}
	return paths
}
