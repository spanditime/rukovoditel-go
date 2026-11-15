package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/spanditime/rukovoditel-go/api"
)

func researchProbe(ctx context.Context, client *api.Client) error {
	entities, err := client.GetEntities(ctx)
	if err != nil {
		return fmt.Errorf("research get_entities: %w", err)
	}
	if err := describeArray("get_entities", entities); err != nil {
		return err
	}
	fields, err := client.GetEntityFields(ctx, 39)
	if err != nil {
		return fmt.Errorf("research get_entity_fields: %w", err)
	}
	var fieldMap map[string]json.RawMessage
	if err := json.Unmarshal(fields, &fieldMap); err != nil {
		return fmt.Errorf("decode research fields: %w", err)
	}
	fieldList := make([]json.RawMessage, 0, len(fieldMap))
	for _, raw := range fieldMap {
		fieldList = append(fieldList, raw)
	}
	if err := describeObjects("get_entity_fields entity=39", fieldList); err != nil {
		return err
	}
	for _, id := range []string{"419", "420", "422", "423", "428", "430"} {
		var field struct {
			Configuration string `json:"configuration"`
		}
		if err := json.Unmarshal(fieldMap[id], &field); err != nil {
			return fmt.Errorf("decode field %s configuration: %w", id, err)
		}
		var configuration map[string]json.RawMessage
		if err := json.Unmarshal([]byte(field.Configuration), &configuration); err != nil {
			fmt.Printf("field %s configuration JSON type: %s\n", id, jsonType(json.RawMessage(field.Configuration)))
			continue
		}
		fmt.Printf("field %s configuration keys: %s\n", id, sortedKeys(configuration))
	}
	choices, err := client.GetFieldChoices(ctx, 39, 419)
	if err != nil {
		return fmt.Errorf("research get_field_choices: %w", err)
	}
	if err := describeArray("get_field_choices entity=39 field=419", choices); err != nil {
		return err
	}
	buttons, err := client.GetProcessButtons(ctx, 39, nil)
	if err != nil {
		return fmt.Errorf("research get_process_buttons: %w", err)
	}
	if err := describeArray("get_process_buttons entity=39", buttons); err != nil {
		return err
	}
	one := int64(1)
	buttons, err = client.GetProcessButtons(ctx, 39, &one)
	if err != nil {
		return fmt.Errorf("research get_process_buttons item=1: %w", err)
	}
	if err := describeArray("get_process_buttons entity=39 item=1", buttons); err != nil {
		return err
	}
	response, err := client.Do(ctx, api.Request{Action: "select", EntityID: 39,
		Params: map[string]any{"rows_per_page": 10}})
	if err != nil {
		return fmt.Errorf("research select: %w", err)
	}
	return describeArray("select entity=39 rows_per_page=10", response.Data)
}

func describeArray(label string, raw json.RawMessage) error {
	var objects []json.RawMessage
	if err := json.Unmarshal(raw, &objects); err != nil {
		return fmt.Errorf("decode %s: %w", label, err)
	}
	return describeObjects(label, objects)
}

func describeObjects(label string, objects []json.RawMessage) error {
	type fieldShape struct {
		present int
		empty   int
		types   map[string]int
	}
	shapes := make(map[string]*fieldShape)
	for _, raw := range objects {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			return fmt.Errorf("decode %s object: %w", label, err)
		}
		for key, value := range object {
			shape := shapes[key]
			if shape == nil {
				shape = &fieldShape{types: make(map[string]int)}
				shapes[key] = shape
			}
			shape.present++
			shape.types[jsonType(value)]++
			var textValue string
			if len(value) > 0 && value[0] == '"' && json.Unmarshal(value, &textValue) == nil && textValue == "" {
				shape.empty++
			}
		}
	}
	fmt.Printf("%s objects=%d\n", label, len(objects))
	keys := make([]string, 0, len(shapes))
	for key := range shapes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		shape := shapes[key]
		typeKeys := make([]string, 0, len(shape.types))
		for typ := range shape.types {
			typeKeys = append(typeKeys, typ)
		}
		sort.Strings(typeKeys)
		counts := make([]string, 0, len(typeKeys))
		for _, typ := range typeKeys {
			counts = append(counts, fmt.Sprintf("%s:%d", typ, shape.types[typ]))
		}
		fmt.Printf("  %s present=%d empty_strings=%d types=%s\n", key, shape.present, shape.empty, strings.Join(counts, ","))
	}
	return nil
}

func sortedKeys(values map[string]json.RawMessage) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}
