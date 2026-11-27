package server

import (
	"encoding/json/v2"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/policy"
)

func getModels(t *testing.T, method, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	h, secret := newModelServer(t, "http://127.0.0.1:1")
	req := httptest.NewRequest(method, "/v1/models", strings.NewReader(body))
	setCallHeaders(req, secret)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestModelsListsThePolicysMenu(t *testing.T) {
	rec := getModels(t, "GET", "", nil)
	if rec.Code != 200 {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	var got modelList
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := modelEntry{ID: "vendor/m", Name: "M", Vendor: "vendor", Kind: "language",
		Caps: modelCaps{Tools: true, ReasoningEfforts: []string{}},
		// No cache-write price in models.dev: the catalog charges input price.
		ReferencePrice: referencePrice{InputPerMTok: 3, OutputPerMTok: 15, CacheReadPerMTok: 0.3, CacheWritePerMTok: 3},
		Available:      true}
	if len(got.Data) != 1 || !reflect.DeepEqual(got.Data[0], want) {
		t.Errorf("entry:\n got %+v\nwant %+v", got.Data, want)
	}
	// Products never learn who serves a model.
	if strings.Contains(rec.Body.String(), "gw") {
		t.Errorf("the upstream leaked: %s", rec.Body)
	}
}

func TestModelsInlinePolicyHandshake(t *testing.T) {
	body := `{"name":"mine","models":["vendor/*"]}`
	hash, _ := policy.Hash([]byte(body))
	inline := map[string]string{"x-helm-policy": "", "x-helm-policy-hash": hash}

	if rec := getModels(t, "GET", "", inline); rec.Code != 409 {
		t.Fatalf("GET with an unknown hash: %d %s", rec.Code, rec.Body)
	}
	rec := getModels(t, "POST", `{"policy":`+body+`}`, inline)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"vendor/m"`) {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
}

func TestModelsNeedsATenant(t *testing.T) {
	if rec := getModels(t, "GET", "", map[string]string{"x-helm-tenant": ""}); rec.Code != 400 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
