package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// modelsDev serves an api.json listing n models under one provider.
func modelsDev(t *testing.T, n int, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		var models []string
		for i := range n {
			models = append(models, fmt.Sprintf(`"m%d":{"name":"M%d","modalities":{"input":["text"],"output":["text"]},"limit":{"context":1,"output":1}}`, i, i))
		}
		fmt.Fprintf(w, `{"acme":{"name":"Acme","models":{%s}}}`, strings.Join(models, ","))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetch(t *testing.T) {
	ok := modelsDev(t, 150, http.StatusOK)
	raw, err := Fetch(context.Background(), ok.Client(), ok.URL)
	if err != nil || raw.ModelCount() != 150 {
		t.Fatalf("got %d models, err %v", raw.ModelCount(), err)
	}

	truncated := modelsDev(t, 3, http.StatusOK)
	if _, err := Fetch(context.Background(), truncated.Client(), truncated.URL); err == nil {
		t.Error("a page listing 3 models must be refused")
	}

	down := modelsDev(t, 150, http.StatusBadGateway)
	if _, err := Fetch(context.Background(), down.Client(), down.URL); err == nil {
		t.Error("a non-200 must be refused")
	}
}

func TestCheckReplacement(t *testing.T) {
	big := Build(Raw{"p": {Models: models(100)}}, listed("p"), nil)
	small := Build(Raw{"p": {Models: models(70)}}, listed("p"), nil)
	near := Build(Raw{"p": {Models: models(85)}}, listed("p"), nil)

	if err := CheckReplacement(big, small); err == nil {
		t.Error("losing 30% of endpoints must be refused")
	}
	if err := CheckReplacement(big, near); err != nil {
		t.Errorf("losing 15%% is fine: %v", err)
	}
	if err := CheckReplacement(nil, small); err != nil {
		t.Errorf("the first catalog has nothing to compare against: %v", err)
	}
}

func models(n int) map[string]RawModel {
	out := map[string]RawModel{}
	for i := range n {
		id := fmt.Sprintf("acme/m%d", i)
		out[id] = chat(id, "")
	}
	return out
}
