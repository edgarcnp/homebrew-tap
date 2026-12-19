package descriptor

func schemaToJSON(schema *Schema) *orderedMap {
	out := newOrderedMap()
	switch schema.Kind {
	case schemaString:
		if schema.HasDefault {
			out.Set("default", schema.Default)
		}
		out.Set("type", "string")
		if schema.MinLength > 0 {
			out.Set("minLength", schema.MinLength)
		}
		if schema.Pattern != "" {
			out.Set("pattern", schema.Pattern)
		}
	case schemaBoolean:
		if schema.HasDefault {
			out.Set("default", schema.Default)
		}
		out.Set("type", "boolean")
	case schemaLiteral:
		out.Set("type", "string")
		out.Set("const", schema.Literal)
	case schemaEnum:
		if schema.HasDefault {
			out.Set("default", schema.Default)
		}
		out.Set("type", "string")
		out.Set("enum", schema.Enum)
	case schemaArray:
		if schema.MinItems > 0 {
			out.Set("minItems", schema.MinItems)
		}
		out.Set("type", "array")
		out.Set("items", schemaToJSON(schema.Items))
	case schemaObject:
		out.Set("type", "object")
		properties := newOrderedMap()
		required := make([]string, 0, len(schema.Fields))
		for _, field := range schema.Fields {
			properties.Set(field.Name, schemaToJSON(field.Schema))
			if !field.Optional && !field.Schema.HasDefault {
				required = append(required, field.Name)
			}
		}
		out.Set("properties", properties)
		if len(required) > 0 {
			out.Set("required", required)
		}
		out.Set("additionalProperties", false)
	case schemaRecord:
		out.Set("type", "object")
		propertyNames := newOrderedMap()
		propertyNames.Set("type", "string")
		if schema.KeyPattern != "" {
			propertyNames.Set("pattern", schema.KeyPattern)
		}
		out.Set("propertyNames", propertyNames)
		out.Set("additionalProperties", schemaToJSON(schema.Value))
	case schemaUnion:
		options := make([]any, len(schema.Options))
		for index, option := range schema.Options {
			options[index] = schemaToJSON(option)
		}
		out.Set("anyOf", options)
	case schemaOneOf:
		branches := make([]any, len(schema.Branches))
		for index, branch := range schema.Branches {
			branches[index] = schemaToJSON(branch)
		}
		out.Set("oneOf", branches)
	}
	return out
}

// DescriptorJSONSchema returns the generated JSON Schema document.
func DescriptorJSONSchema() *orderedMap {
	root := newOrderedMap()
	root.Set("$schema", "https://json-schema.org/draft/2020-12/schema")
	schema := appDescriptorSchema()
	branches := make([]any, len(schema.Branches))
	for index, branch := range schema.Branches {
		branches[index] = schemaToJSON(branch)
	}
	root.Set("oneOf", branches)
	return root
}
