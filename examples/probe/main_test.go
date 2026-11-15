package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/spanditime/rukovoditel-go/api"
)

func TestRequiredFieldIDs(t *testing.T) {
	got, err := requiredFieldIDs([]byte(`{"420":{"is_required":"1"},"418":{"is_required":"1"},"419":{"is_required":"0"},"421":{"is_required":null}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"418", "420"}) {
		t.Errorf("required IDs = %v", got)
	}
}

func TestWriteProbeCleansUpOnlyInsertedItemAfterSelectError(t *testing.T) {
	t.Setenv("RUKOVODITEL_USERNAME", "user")
	var marker string
	var deleteCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		switch r.PostForm.Get("action") {
		case "insert":
			if r.PostForm.Get("entity_id") != "39" {
				t.Errorf("insert entity_id = %q", r.PostForm.Get("entity_id"))
			}
			if r.PostForm.Get("items[parent_item_id]") != "1366" {
				t.Errorf("missing parent item: %q", r.PostForm.Get("items[parent_item_id]"))
			}
			marker = r.PostForm.Get("items[field_418]")
			if marker == "" {
				t.Error("missing probe marker")
			}
			if r.PostForm.Get("items[field_420]") != "74" || r.PostForm.Get("items[field_426]") != "74" || r.PostForm.Get("items[field_423]") == "" {
				t.Error("required mock fields missing or assigned to another user")
			}
			fmt.Fprint(w, `{"status":"success","data":{"id":42}}`)
		case "select":
			if r.PostForm.Get("entity_id") == "37" {
				if r.PostForm.Get("filters[id]") != "1366" {
					t.Error("parent selection criterion differs")
				}
				fmt.Fprint(w, `{"status":"success","data":[{"id":"1366"}]}`)
				return
			}
			if r.PostForm.Get("entity_id") == "1" {
				fmt.Fprint(w, `{"status":"success","data":[{"id":"74","12":"user"}]}`)
				return
			}
			if r.PostForm.Get("filters[id]") != "42" {
				t.Errorf("select criterion = %q", r.PostForm.Get("filters[id]"))
			}
			fmt.Fprint(w, `{"status":"error","data":null}`)
		case "delete":
			if r.PostForm.Get("entity_id") != "39" {
				t.Errorf("delete entity_id = %q", r.PostForm.Get("entity_id"))
			}
			deleteCount++
			if r.PostForm.Get("delete_by_field[id]") != "42" || len(r.PostForm) != 6 {
				t.Errorf("unsafe cleanup form: %v", r.PostForm)
			}
			fmt.Fprint(w, `{"status":"success","data":null}`)
		default:
			t.Errorf("unexpected action %q", r.PostForm.Get("action"))
		}
	}))
	defer server.Close()
	client, err := api.NewClient(api.Config{Endpoint: server.URL, Key: "key", Username: "user", Password: "pass"})
	if err != nil {
		t.Fatal(err)
	}
	fields := []byte(`{"418":{"is_required":"1"},"420":{"is_required":"1"},"423":{"is_required":"1"},"426":{"is_required":"1"}}`)
	if err := writeProbe(context.Background(), client, fields); err == nil {
		t.Fatal("expected select error")
	}
	if deleteCount != 1 {
		t.Errorf("cleanup calls = %d, want 1", deleteCount)
	}
}

func TestWriteProbeUpdatesOnlyInsertedItemAndDeletesIt(t *testing.T) {
	t.Setenv("RUKOVODITEL_USERNAME", "user")
	var marker string
	var updated bool
	var deleted bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		switch r.PostForm.Get("action") {
		case "select":
			switch r.PostForm.Get("entity_id") {
			case "37":
				fmt.Fprint(w, `{"status":"success","data":[{"id":"1366"}]}`)
			case "1":
				fmt.Fprint(w, `{"status":"success","data":[{"id":"74","12":"user"}]}`)
			case "39":
				if r.PostForm.Get("filters[id]") != "42" {
					t.Errorf("select criterion = %q", r.PostForm.Get("filters[id]"))
				}
				if deleted {
					fmt.Fprint(w, `{"status":"success","data":[]}`)
				} else if updated {
					fmt.Fprintf(w, `{"status":"success","data":[{"id":"42","418":%q}]}`, marker+"-updated")
				} else {
					fmt.Fprintf(w, `{"status":"success","data":[{"id":"42","418":%q}]}`, marker)
				}
			default:
				t.Errorf("unexpected select entity %q", r.PostForm.Get("entity_id"))
			}
		case "insert":
			if r.PostForm.Get("entity_id") != "39" || r.PostForm.Get("items[parent_item_id]") != "1366" {
				t.Error("insert target or parent changed")
			}
			marker = r.PostForm.Get("items[field_418]")
			fmt.Fprint(w, `{"status":"success","data":{"id":"42"}}`)
		case "update":
			if r.PostForm.Get("update_by_field[id]") != "42" || r.PostForm.Get("data[field_418]") != marker+"-updated" {
				t.Errorf("unsafe update form: %v", r.PostForm)
			}
			updated = true
			fmt.Fprint(w, `{"status":"success","data":{}}`)
		case "delete":
			if r.PostForm.Get("delete_by_field[id]") != "42" || len(r.PostForm) != 6 {
				t.Errorf("unsafe delete form: %v", r.PostForm)
			}
			deleted = true
			fmt.Fprint(w, `{"status":"success","data":{}}`)
		default:
			t.Errorf("unexpected action %q", r.PostForm.Get("action"))
		}
	}))
	defer server.Close()
	client, err := api.NewClient(api.Config{Endpoint: server.URL, Key: "key", Username: "user", Password: "pass"})
	if err != nil {
		t.Fatal(err)
	}
	fields := []byte(`{"418":{"is_required":"1"},"420":{"is_required":"1"},"423":{"is_required":"1"},"426":{"is_required":"1"}}`)
	if err := writeProbe(context.Background(), client, fields); err != nil {
		t.Fatal(err)
	}
	if !updated || !deleted {
		t.Errorf("updated=%t deleted=%t", updated, deleted)
	}
}
