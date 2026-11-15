package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/spanditime/rukovoditel-go/api"
	"github.com/spanditime/rukovoditel-go/orm"
	"github.com/spanditime/rukovoditel-go/schema"
)

type filterProbeTask struct {
	ID     int64                      `rukovoditel:"id"`
	Title  json.RawMessage            `rukovoditel:"418"`
	Date   json.RawMessage            `rukovoditel:"423"`
	Choice json.RawMessage            `rukovoditel:"419"`
	Extra  map[string]json.RawMessage `rukovoditel:"-,raw"`
}

type numericProbeTask struct {
	ID     int64           `rukovoditel:"id"`
	Number json.RawMessage `rukovoditel:"221"`
}

// ormFiltersProbe checks typed filters against known items without writing data.
func ormFiltersProbe(ctx context.Context, client *api.Client) error {
	cache, err := schema.NewSchemaCache(client)
	if err != nil {
		return err
	}
	if _, err := cache.Refresh(ctx, 39); err != nil {
		return err
	}
	if _, err := cache.Register(39, filterProbeTask{}); err != nil {
		return err
	}
	repo, err := orm.NewRepository[filterProbeTask](client, cache)
	if err != nil {
		return err
	}
	known, err := repo.Get(ctx, 1)
	if err != nil {
		return err
	}
	var title, choice string
	if json.Unmarshal(known.Title, &title) != nil || title == "" {
		return fmt.Errorf("probe title is unavailable")
	}
	if json.Unmarshal(known.Extra["419_db_value"], &choice) != nil {
		return fmt.Errorf("probe option ID is unavailable")
	}
	optionID, err := strconv.ParseInt(choice, 10, 64)
	if err != nil || optionID <= 0 {
		return fmt.Errorf("probe option ID is invalid")
	}
	checks := []struct {
		name     string
		query    *orm.Query[filterProbeTask]
		contains bool
		empty    bool
	}{
		{"search", repo.Query().Search("Title", title), true, false},
		{"not empty", repo.Query().Empty("Title", false), true, false},
		{"empty", repo.Query().Empty("Title", true), false, false},
		{"choice include", repo.Query().Choice("Choice", optionID, true), true, false},
		{"choice exclude", repo.Query().Choice("Choice", optionID, false), false, false},
		{"date range", repo.Query().DateRange("Date", "2000-01-01", "2099-12-31"), true, false},
		{"multiple", repo.Query().Search("Title", title).Choice("Choice", optionID, true), true, false},
		{"no matches", repo.Query().Search("Title", "__rukovoditel_go_query_probe_no_match__"), false, true},
	}
	for _, check := range checks {
		rows, err := check.query.RowsPerPage(10).OneResponse(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", check.name, err)
		}
		found := false
		for _, item := range rows {
			found = found || item.ID == known.ID
		}
		if found != check.contains || (check.empty && len(rows) != 0) {
			return fmt.Errorf("%s: unexpected result; rows=%d known_item_present=%t", check.name, len(rows), found)
		}
		fmt.Printf("orm filter %s: rows=%d known_item_present=%t\n", check.name, len(rows), found)
	}
	if _, err := cache.Refresh(ctx, 1); err != nil {
		return err
	}
	if _, err := cache.Register(1, numericProbeTask{}); err != nil {
		return err
	}
	numericRepo, err := orm.NewRepository[numericProbeTask](client, cache)
	if err != nil {
		return err
	}
	candidates, err := numericRepo.Query().RowsPerPage(100).OneResponse(ctx)
	if err != nil {
		return err
	}
	var candidateID, threshold int64
	for _, item := range candidates {
		var raw string
		if json.Unmarshal(item.Number, &raw) != nil {
			continue
		}
		value, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(raw), ",", ""), 64)
		if err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) && value > -1e12 && value < 1e12 {
			candidateID, threshold = item.ID, int64(math.Floor(value))-1
			break
		}
	}
	if candidateID == 0 {
		return fmt.Errorf("no numeric probe item in first response")
	}
	rows, err := numericRepo.Query().NumericCompare("Number", ">", threshold).RowsPerPage(1000).OneResponse(ctx)
	if err != nil {
		return err
	}
	for _, item := range rows {
		if item.ID == candidateID {
			fmt.Printf("orm filter numeric compare: rows=%d known_item_present=true\n", len(rows))
			return nil
		}
	}
	return fmt.Errorf("numeric compare: known item absent from filtered response")
}
