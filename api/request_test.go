package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestDoFormRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected request headers or method: %s %v", r.Method, r.Header)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		got, err := url.ParseQuery(string(body))
		if err != nil {
			t.Error(err)
			return
		}
		want := url.Values{
			"key": {"secret-key"}, "username": {"secret-user"}, "password": {"secret-password"},
			"action": {"select"}, "entity_id": {"21"},
			"items[field_338]":    {"Заявка & тест"},
			"filters[157][value]": {"37"}, "filters[157][condition]": {"include"},
			"update_by_field[id][0]": {"37"}, "update_by_field[id][1]": {"38"},
		}
		if got.Encode() != want.Encode() {
			t.Errorf("body = %q, want %q", got.Encode(), want.Encode())
		}
		io.WriteString(w, `{"status":"success","data":[{"338":"value"}]}`)
	}))
	defer server.Close()
	client, err := NewClient(testConfig(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(context.Background(), Request{Action: "select", EntityID: 21, Params: map[string]any{
		"items":           map[string]any{"field_338": "Заявка & тест"},
		"filters":         map[string]any{"157": map[string]any{"value": 37, "condition": "include"}},
		"update_by_field": map[string]any{"id": []int{37, 38}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Data) != `[{"338":"value"}]` {
		t.Fatalf("data = %s", resp.Data)
	}
}

func TestDoPreservesEndpointQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Query().Get("demo_id") != "5051" {
			t.Errorf("method=%s query=%v", r.Method, r.URL.Query())
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("action") != "get_entities" || r.PostForm.Get("key") != "secret-key" || r.URL.Query().Has("key") {
			t.Errorf("request parameters were misplaced")
		}
		io.WriteString(w, `{"status":"success","data":[]}`)
	}))
	defer server.Close()
	client, err := NewClient(testConfig(server.URL + "/api/rest.php?demo_id=5051"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(context.Background(), Request{Action: "get_entities"}); err != nil {
		t.Fatal(err)
	}
}

func TestDoErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		kind string
	}{
		{"http", 503, "secret-password", "http"},
		{"decode", 200, "{", "decode"},
		{"api", 200, `{"status":"failure","data":"secret-password","extra":1}`, "api"},
		{"limit", 200, strings.Repeat("x", (32<<20)+1), "limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.code); io.WriteString(w, tc.body) }))
			defer server.Close()
			client, err := NewClient(testConfig(server.URL))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Do(context.Background(), Request{Action: "select"})
			if err == nil || strings.Contains(err.Error(), "secret-password") {
				t.Fatalf("error = %v", err)
			}
			switch tc.kind {
			case "http":
				var e *HTTPError
				if !errors.As(err, &e) || e.StatusCode != 503 || string(e.Body) != tc.body {
					t.Fatalf("HTTP error = %v", err)
				}
			case "api":
				var e *APIError
				if !errors.As(err, &e) || string(e.Body) != tc.body || string(e.Data) != `"secret-password"` {
					t.Fatalf("API error = %v", err)
				}
			case "limit":
				if !strings.Contains(err.Error(), "size limit") {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDoContextAndTransportError(t *testing.T) {
	cause := errors.New("secret-key transport failed")
	cfg := testConfig("https://example.com/api/rest.php")
	cfg.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, cause })}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Do(context.Background(), Request{Action: "select"})
	if !errors.Is(err, cause) || !errors.Is(err, ErrResourceUnavailable) || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("transport error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cfg.HTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, req.Context().Err()
	})}
	client, err = NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Do(ctx, Request{Action: "select"})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrResourceUnavailable) {
		t.Fatalf("context error = %v", err)
	}
}

func TestDoHTTPErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		code int
		want error
	}{
		{http.StatusUnauthorized, ErrUnauthorized},
		{http.StatusForbidden, ErrForbidden},
		{http.StatusNotFound, ErrResourceUnavailable},
		{http.StatusGone, ErrResourceUnavailable},
		{http.StatusInternalServerError, nil},
	} {
		t.Run(strconv.Itoa(tc.code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				io.WriteString(w, "private response")
			}))
			defer server.Close()
			client, err := NewClient(testConfig(server.URL))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Do(context.Background(), Request{Action: "select"})
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) || httpErr.StatusCode != tc.code || string(httpErr.Body) != "private response" {
				t.Fatalf("error = %v", err)
			}
			for _, category := range []error{ErrUnauthorized, ErrForbidden, ErrResourceUnavailable} {
				if errors.Is(err, category) != (category == tc.want) {
					t.Errorf("category %v: error = %v", category, err)
				}
			}
		})
	}
}

func TestDoAccessDeniedCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want bool
	}{
		{"api denial", 200, `{"status":"error","error_code":"access_denied","error_message":"Access denied"}`, true},
		{"http denial", 500, `{"status":"error","error_code":"access_denied","error_message":"Access denied"}`, true},
		{"wrong password", 500, `{"status":"error","error_code":"login_fail","error_message":"private"}`, false},
		{"other code", 200, `{"status":"error","error_code":"other"}`, false},
		{"numeric code", 500, `{"status":"error","error_code":500}`, false},
		{"message only", 200, `{"status":"error","error_message":"Access denied"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			client, err := NewClient(testConfig(server.URL))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Do(context.Background(), Request{Action: "get_entities"})
			if errors.Is(err, ErrAccessDenied) != tc.want {
				t.Fatalf("error = %v", err)
			}
			if tc.code == 200 {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || string(apiErr.Body) != tc.body {
					t.Fatalf("API error = %v", err)
				}
			} else {
				var httpErr *HTTPError
				if !errors.As(err, &httpErr) || string(httpErr.Body) != tc.body {
					t.Fatalf("HTTP error = %v", err)
				}
			}
		})
	}
}

func TestDoLoginFailedCode(t *testing.T) {
	for _, code := range []int{200, 500} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				io.WriteString(w, `{"status":"error","error_code":"login_fail","error_message":"private"}`)
			}))
			defer server.Close()
			client, err := NewClient(testConfig(server.URL))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Do(context.Background(), Request{Action: "get_entities"})
			if !errors.Is(err, ErrLoginFailed) || errors.Is(err, ErrAccessDenied) || strings.Contains(err.Error(), "private") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestDoJSONRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type = %q", r.Header.Get("Content-Type"))
		}
		body, _ := io.ReadAll(r.Body)
		for _, fragment := range []string{`"action":"select"`, `"key":"secret-key"`, `"entity_id":21`} {
			if !strings.Contains(string(body), fragment) {
				t.Errorf("JSON body missing %s", fragment)
			}
		}
		io.WriteString(w, `{"status":"success","data":[]}`)
	}))
	defer server.Close()
	cfg := testConfig(server.URL)
	cfg.Encoding = JSONEncoding
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(context.Background(), Request{Action: "select", EntityID: 21}); err != nil {
		t.Fatal(err)
	}
}

func TestClientConcurrentUse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		if r.PostForm.Get("key") != "secret-key" || r.PostForm.Get("action") != "select" {
			t.Error("request lost shared configuration")
		}
		io.WriteString(w, `{"status":"success","data":`+strconv.Quote(r.PostForm.Get("entity_id"))+`}`)
	}))
	defer server.Close()
	client, err := NewClient(testConfig(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	const workers = 32
	var wg sync.WaitGroup
	for i := 1; i <= workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			resp, err := client.Do(context.Background(), Request{Action: "select", EntityID: int64(id)})
			if err != nil || string(resp.Data) != strconv.Quote(strconv.Itoa(id)) {
				t.Errorf("request %d: data=%s error=%v", id, resp.Data, err)
			}
		}(i)
	}
	wg.Wait()
}
