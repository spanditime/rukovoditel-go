// Command probe runs an explicitly enabled integration check on a test server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spanditime/rukovoditel-go/api"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	write := flag.Bool("write", false, "create and clean up one item in test entity 39")
	multi := flag.Bool("multi", false, "also test update and delete on two newly created items")
	research := flag.Bool("research", false, "summarize read-only metadata and item JSON shapes")
	ormFilters := flag.Bool("orm-filters", false, "check typed filters on known test items without writing")
	page := flag.Bool("page", false, "compare candidate page parameter in REST select")
	flag.Parse()
	if os.Getenv("RUKOVODITEL_PROBE") != "1" {
		return fmt.Errorf("set RUKOVODITEL_PROBE=1 to enable the manual probe")
	}
	endpoint := os.Getenv("RUKOVODITEL_ENDPOINT")
	if endpoint == "" || endpoint != os.Getenv("RUKOVODITEL_TEST_ENDPOINT") {
		return fmt.Errorf("RUKOVODITEL_TEST_ENDPOINT must exactly match the configured endpoint")
	}
	version := os.Getenv("RUKOVODITEL_SERVER_VERSION")
	if version == "" {
		return fmt.Errorf("RUKOVODITEL_SERVER_VERSION is required")
	}
	if *write && os.Getenv("RUKOVODITEL_PROBE_WRITE") != "1" {
		return fmt.Errorf("set RUKOVODITEL_PROBE_WRITE=1 for the write scenario")
	}
	if *multi && !*write {
		return fmt.Errorf("-multi requires -write")
	}
	if *ormFilters && *write {
		return fmt.Errorf("-orm-filters and -write must run separately")
	}
	if *page && *write {
		return fmt.Errorf("-page and -write must run separately")
	}
	client, err := api.NewClient(api.Config{
		Endpoint: endpoint,
		Key:      os.Getenv("RUKOVODITEL_KEY"),
		Username: os.Getenv("RUKOVODITEL_USERNAME"),
		Password: os.Getenv("RUKOVODITEL_PASSWORD"),
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	fmt.Printf("server version (operator supplied): %s\n", version)
	var taskFields json.RawMessage
	for _, entityID := range []int64{1, 39} {
		fields, err := client.GetEntityFields(ctx, entityID)
		if err != nil {
			return fmt.Errorf("get_entity_fields %d: %w", entityID, err)
		}
		var fieldMap map[string]json.RawMessage
		if err := json.Unmarshal(fields, &fieldMap); err != nil {
			return fmt.Errorf("decode fields: %w", err)
		}
		fmt.Printf("get_entity_fields entity=%d fields=%d\n", entityID, len(fieldMap))
		if entityID == 39 {
			taskFields = fields
			required, err := requiredFieldIDs(fields)
			if err != nil {
				return err
			}
			fmt.Printf("entity=39 is_required=1 field IDs: %s\n", strings.Join(required, ","))
		}
		buttons, err := client.GetProcessButtons(ctx, entityID, nil)
		if err != nil {
			return fmt.Errorf("get_process_buttons %d: %w", entityID, err)
		}
		var buttonList []json.RawMessage
		if err := json.Unmarshal(buttons, &buttonList); err != nil {
			return fmt.Errorf("decode buttons: %w", err)
		}
		fmt.Printf("get_process_buttons entity=%d buttons=%d\n", entityID, len(buttonList))
		one := 1
		items, err := client.Select(ctx, entityID, api.SelectParams{RowsPerPage: &one})
		if err != nil {
			return fmt.Errorf("select %d: %w", entityID, err)
		}
		fmt.Printf("select entity=%d rows_per_page=1 rows=%d\n", entityID, len(items))
	}
	if !*write {
		if *page {
			return pageProbe(ctx, client)
		}
		if *research {
			return researchProbe(ctx, client)
		}
		if *ormFilters {
			return ormFiltersProbe(ctx, client)
		}
		return nil
	}
	if err := writeProbe(ctx, client, taskFields); err != nil {
		return err
	}
	if *multi {
		selfID, err := currentUserID(ctx, client)
		if err != nil {
			return err
		}
		return multiCriteriaProbe(ctx, client, selfID)
	}
	return nil
}

func requiredFieldIDs(raw json.RawMessage) ([]string, error) {
	var fields map[string]struct {
		IsRequired any `json:"is_required"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("decode required fields: %w", err)
	}
	var ids []string
	for id, field := range fields {
		if field.IsRequired == "1" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func pageProbe(ctx context.Context, client *api.Client) error {
	var first []string
	var firstThree []string
	seen := make(map[string]bool)
	for _, tc := range []struct {
		name string
		page int
	}{{"absent", 0}, {"1", 1}, {"2", 2}, {"3", 3}, {"1000", 1000}, {"1001", 1001}} {
		params := map[string]any{"rows_per_page": 2}
		if tc.page != 0 {
			params["page"] = tc.page
		}
		resp, err := client.Do(ctx, api.Request{Action: "select", EntityID: 39, Params: params})
		if err != nil {
			return fmt.Errorf("select page=%s: %w", tc.name, err)
		}
		var rows []struct {
			ID json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal(resp.Data, &rows); err != nil {
			return fmt.Errorf("decode select page=%s: %w", tc.name, err)
		}
		ids := make([]string, len(rows))
		overlap := 0
		for i, row := range rows {
			ids[i] = string(row.ID)
			if seen[ids[i]] {
				overlap++
			}
		}
		if tc.page == 0 {
			first = ids
		}
		for _, id := range ids {
			seen[id] = true
		}
		if tc.page >= 1 && tc.page <= 3 {
			firstThree = append(firstThree, ids...)
		}
		fmt.Printf("select page=%s rows=%d same_as_absent=%t overlap_with_previous=%d\n", tc.name, len(ids), strings.Join(ids, ",") == strings.Join(first, ","), overlap)
	}
	resp, err := client.Do(ctx, api.Request{Action: "select", EntityID: 39, Params: map[string]any{"rows_per_page": 6}})
	if err != nil {
		return fmt.Errorf("select baseline six: %w", err)
	}
	var rows []struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(resp.Data, &rows); err != nil {
		return fmt.Errorf("decode baseline six: %w", err)
	}
	baseline := make([]string, len(rows))
	for i, row := range rows {
		baseline[i] = string(row.ID)
	}
	fmt.Printf("select first_three_pages_match_six=%t baseline_rows=%d\n", strings.Join(firstThree, ",") == strings.Join(baseline, ","), len(rows))
	return nil
}

func writeProbe(ctx context.Context, client *api.Client, taskFields json.RawMessage) (runErr error) {
	const entityID int64 = 39
	const parentEntityID int64 = 37
	const parentItemID int64 = 1366
	required, err := requiredFieldIDs(taskFields)
	if err != nil {
		return err
	}
	if strings.Join(required, ",") != "418,420,423,426" {
		return fmt.Errorf("required fields of test entity 39 changed; inspect metadata before writing")
	}
	parents, err := client.Select(ctx, parentEntityID, api.SelectParams{Filters: map[string]any{"id": parentItemID}})
	if err != nil || len(parents) != 1 || parents[0]["id"] != strconv.FormatInt(parentItemID, 10) {
		return fmt.Errorf("test parent item 1366 was not verified")
	}
	selfID, err := currentUserID(ctx, client)
	if err != nil {
		return err
	}
	marker := "rukovoditel-go-probe-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	fmt.Printf("write marker: %s\n", marker)
	insert, err := client.Do(ctx, api.Request{Action: "insert", EntityID: entityID,
		Params: map[string]any{"items": map[string]any{
			"parent_item_id": parentItemID,
			"field_418":      marker,
			"field_420":      selfID,
			"field_423":      time.Now().Format("2006-01-02"),
			"field_426":      selfID,
		}}})
	if err != nil {
		var httpErr *api.HTTPError
		if errors.As(err, &httpErr) {
			fmt.Printf("insert HTTP status=%d body=%s\n", httpErr.StatusCode, bodyShape(httpErr.Body))
		}
		return fmt.Errorf("insert probe item: %w", err)
	}
	fmt.Printf("insert data JSON type: %s\n", jsonType(insert.Data))
	var result struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(insert.Data, &result); err != nil {
		return fmt.Errorf("decode insert data: %w", err)
	}
	var id int64
	if err := json.Unmarshal(result.ID, &id); err != nil {
		var s string
		if err := json.Unmarshal(result.ID, &s); err != nil {
			return fmt.Errorf("insert ID has unknown form; locate item by marker %s", marker)
		}
		id, err = strconv.ParseInt(s, 10, 64)
		if err != nil {
			return fmt.Errorf("parse insert ID: %w", err)
		}
	}
	if id <= 0 {
		return fmt.Errorf("insert returned nonpositive ID; locate item by marker %s", marker)
	}
	fmt.Printf("insert ID JSON type: %s\n", jsonType(result.ID))
	deleted := false
	defer func() {
		if deleted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, cleanupErr := client.Do(cleanupCtx, api.Request{Action: "delete", EntityID: entityID,
			Params: map[string]any{"delete_by_field": map[string]any{"id": id}}})
		if cleanupErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("cleanup failed for probe item ID %d: %w", id, cleanupErr))
		}
	}()
	criteria := map[string]any{"id": id}
	items, err := client.Select(ctx, entityID, api.SelectParams{Filters: criteria})
	if err != nil {
		return fmt.Errorf("select inserted item: %w", err)
	}
	fmt.Printf("select inserted item rows=%d\n", len(items))
	if len(items) != 1 || items[0]["418"] != marker {
		return fmt.Errorf("inserted item could not be verified; cleanup will run")
	}
	updatedMarker := marker + "-updated"
	updateResp, err := client.Do(ctx, api.Request{Action: "update", EntityID: entityID,
		Params: map[string]any{
			"data":            map[string]any{"field_418": updatedMarker},
			"update_by_field": criteria,
		}})
	if err != nil {
		return fmt.Errorf("update probe item: %w", err)
	}
	fmt.Printf("update data JSON type: %s\n", jsonType(updateResp.Data))
	items, err = client.Select(ctx, entityID, api.SelectParams{Filters: criteria})
	if err != nil {
		return fmt.Errorf("select updated item: %w", err)
	}
	if len(items) != 1 || items[0]["418"] != updatedMarker {
		return fmt.Errorf("updated item could not be verified; cleanup will run")
	}
	fmt.Println("update verified by select")
	deleteResp, err := client.Do(ctx, api.Request{Action: "delete", EntityID: entityID,
		Params: map[string]any{"delete_by_field": criteria}})
	if err != nil {
		return fmt.Errorf("delete probe item: %w", err)
	}
	fmt.Printf("delete data JSON type: %s\n", jsonType(deleteResp.Data))
	items, err = client.Select(ctx, entityID, api.SelectParams{Filters: criteria})
	if err != nil {
		return fmt.Errorf("select deleted item: %w", err)
	}
	if len(items) != 0 {
		return fmt.Errorf("deleted item still selected; cleanup will retry")
	}
	deleted = true
	fmt.Println("delete verified by empty select")
	return nil
}

func multiCriteriaProbe(ctx context.Context, client *api.Client, selfID string) (runErr error) {
	const entityID int64 = 39
	const parentItemID int64 = 1366
	marker := "rukovoditel-go-multi-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	var ids []int64
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for _, id := range ids {
			items, err := client.Select(cleanupCtx, entityID, api.SelectParams{Filters: map[string]any{"id": id}})
			if err != nil {
				runErr = errors.Join(runErr, fmt.Errorf("verify cleanup of probe item ID %d: %w", id, err))
				continue
			}
			if len(items) == 0 {
				continue
			}
			if err := client.Delete(cleanupCtx, entityID, map[string]any{"id": id}); err != nil {
				runErr = errors.Join(runErr, fmt.Errorf("cleanup probe item ID %d: %w", id, err))
			}
		}
	}()
	for i := 0; i < 2; i++ {
		label := marker + "-" + strconv.Itoa(i)
		result, err := client.Insert(ctx, entityID, map[string]any{
			"parent_item_id": parentItemID,
			"field_418":      label,
			"field_420":      selfID,
			"field_423":      time.Now().Format("2006-01-02"),
			"field_426":      selfID,
		})
		if err != nil {
			return fmt.Errorf("insert multi probe item %d: %w; search for marker %s", i, err, marker)
		}
		if result.ID <= 0 {
			return fmt.Errorf("invalid multi probe ID; search for marker %s", marker)
		}
		ids = append(ids, result.ID)
		items, err := client.Select(ctx, entityID, api.SelectParams{Filters: map[string]any{"id": result.ID}})
		if err != nil || len(items) != 1 || items[0]["418"] != label {
			return fmt.Errorf("multi probe item %d not verified before update", i)
		}
	}
	filterIDs := strconv.FormatInt(ids[0], 10) + "," + strconv.FormatInt(ids[1], 10)
	for _, tc := range []struct {
		name string
		opts api.SelectParams
		want int
	}{
		{"baseline", api.SelectParams{Filters: map[string]any{"id": filterIDs}}, 2},
		{"limit=0", api.SelectParams{Filters: map[string]any{"id": filterIDs}, Limit: intPtr(0)}, 2},
		{"limit=1", api.SelectParams{Filters: map[string]any{"id": filterIDs}, Limit: intPtr(1)}, 1},
		{"rows_per_page=1", api.SelectParams{Filters: map[string]any{"id": filterIDs}, RowsPerPage: intPtr(1)}, 1},
	} {
		items, err := client.Select(ctx, entityID, tc.opts)
		if err != nil {
			return fmt.Errorf("pagination probe %s: %w", tc.name, err)
		}
		fmt.Printf("pagination %s rows=%d\n", tc.name, len(items))
		if len(items) != tc.want {
			return fmt.Errorf("pagination %s: got %d rows, want %d", tc.name, len(items), tc.want)
		}
	}
	updatedMarker := marker + "-updated"
	updateResp, err := client.Do(ctx, api.Request{Action: "update", EntityID: entityID, Params: map[string]any{
		"data":            map[string]any{"field_418": updatedMarker},
		"update_by_field": map[string]any{"id": ids},
	}})
	if err != nil {
		return fmt.Errorf("update two probe items: %w", err)
	}
	fmt.Printf("multi update data JSON type: %s\n", jsonType(updateResp.Data))
	for _, id := range ids {
		items, err := client.Select(ctx, entityID, api.SelectParams{Filters: map[string]any{"id": id}})
		if err != nil || len(items) != 1 || items[0]["418"] != updatedMarker {
			return fmt.Errorf("multi update not verified for probe item ID %d", id)
		}
	}
	fmt.Println("multi update verified for both probe items")
	fieldMarker := marker + "-field-updated"
	fieldResp, err := client.Do(ctx, api.Request{Action: "update", EntityID: entityID, Params: map[string]any{
		"data":            map[string]any{"field_418": fieldMarker},
		"update_by_field": map[string]any{"field_418": updatedMarker},
	}})
	if err != nil {
		return fmt.Errorf("update probe items by field: %w", err)
	}
	fmt.Printf("field update data JSON type: %s\n", jsonType(fieldResp.Data))
	for _, id := range ids {
		items, err := client.Select(ctx, entityID, api.SelectParams{Filters: map[string]any{"id": id}})
		if err != nil || len(items) != 1 || items[0]["418"] != fieldMarker {
			return fmt.Errorf("field update not verified for probe item ID %d", id)
		}
	}
	fmt.Println("field update verified for both probe items")
	deleteResp, err := client.Do(ctx, api.Request{Action: "delete", EntityID: entityID, Params: map[string]any{
		"delete_by_field": map[string]any{"id": ids},
	}})
	if err != nil {
		return fmt.Errorf("delete two probe items: %w", err)
	}
	fmt.Printf("multi delete data JSON type: %s\n", jsonType(deleteResp.Data))
	for _, id := range ids {
		items, err := client.Select(ctx, entityID, api.SelectParams{Filters: map[string]any{"id": id}})
		if err != nil || len(items) != 0 {
			return fmt.Errorf("multi delete not verified for probe item ID %d", id)
		}
	}
	fmt.Println("multi delete verified for both probe items")
	ids = nil
	return nil
}

func intPtr(value int) *int { return &value }

func currentUserID(ctx context.Context, client *api.Client) (string, error) {
	username := os.Getenv("RUKOVODITEL_USERNAME")
	ten := 10
	users, err := client.Select(ctx, 1, api.SelectParams{
		SelectFields: []int64{12},
		Filters:      map[string]any{"12": map[string]any{"value": username, "condition": "search"}},
		RowsPerPage:  &ten,
	})
	if err != nil {
		return "", fmt.Errorf("find current test user: %w", err)
	}
	var id string
	for _, user := range users {
		if user["12"] != username {
			continue
		}
		if id != "" {
			return "", fmt.Errorf("multiple exact current users found")
		}
		id, _ = user["id"].(string)
	}
	if id == "" {
		return "", fmt.Errorf("current test user not found")
	}
	if parsed, err := strconv.ParseInt(id, 10, 64); err != nil || parsed <= 0 {
		return "", fmt.Errorf("current test user ID is not a positive integer")
	}
	return id, nil
}

func jsonType(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "absent"
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return "invalid JSON"
	}
	switch value.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	default:
		return "unknown"
	}
}

func bodyShape(body []byte) string {
	var value map[string]json.RawMessage
	if json.Unmarshal(body, &value) != nil {
		return "non-object or invalid JSON"
	}
	shape := make(map[string]string, len(value))
	for key, raw := range value {
		shape[key] = jsonType(raw)
	}
	encoded, _ := json.Marshal(shape)
	return string(encoded)
}
