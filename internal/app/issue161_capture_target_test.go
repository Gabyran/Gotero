package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"gotero/internal/store"
)

func TestCaptureTargetsFollowsSelectedCollectionInApp(t *testing.T) {
	a, _ := freshApp(t)
	cid1 := addColl(t, a, "COLLPOES", "Poesía")
	cid2 := addColl(t, a, "COLLNOVL", "Novela")
	a.load()

	a.startCaptureServerWith(captureServerOptions{ephemeral: true})
	t.Cleanup(a.stopCaptureServer)

	baseURL := "http://" + a.captureServer().Addr()
	pairID, _ := startPairingHTTP(t, baseURL, "Test Extension", "chrome")
	if _, err := a.captureServer().ApprovePairing(pairID); err != nil {
		t.Fatal(err)
	}
	status, raw := doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/pair/status?id="+pairID, "", nil)
	if status != http.StatusOK {
		t.Fatalf("pair status = %d body = %s", status, raw)
	}
	var poll struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &poll); err != nil || poll.Token == "" {
		t.Fatalf("unexpected poll response: %s %v", raw, err)
	}

	getSelected := func() (string, string) {
		t.Helper()
		st, body := doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/targets", poll.Token, nil)
		if st != http.StatusOK {
			t.Fatalf("targets status = %d body = %s", st, body)
		}
		var res struct {
			Selected struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"selected"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			t.Fatalf("decode targets: %v (%s)", err, body)
		}
		return res.Selected.ID, res.Selected.Name
	}

	if id, _ := getSelected(); id != "L1" {
		t.Fatalf("initial selected target = %q, want L1", id)
	}

	a.selectScope("coll", cid1, "Poesía")
	wantC1 := fmt.Sprintf("C%d", cid1)
	if id, name := getSelected(); id != wantC1 || name != "Poesía" {
		t.Fatalf("after selecting Poesía: target = (%q, %q), want (%q, %q)", id, name, wantC1, "Poesía")
	}

	st, body := doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/save", poll.Token, map[string]any{
		"items": []map[string]any{
			{"itemType": "journalArticle", "title": "Paper in Poesía"},
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("save without explicit target status = %d body = %s", st, body)
	}
	savedItem := itemByTitle(t, a.st, "Paper in Poesía")
	savedID, err := a.st.ItemIDByKey(1, savedItem.Key)
	if err != nil || savedID == 0 {
		t.Fatalf("saved item id = %d err = %v", savedID, err)
	}
	colls, err := a.st.ItemCollections(savedID)
	if err != nil || !slices.Contains(colls, cid1) {
		t.Fatalf("saved item collections = %v (err=%v), want to contain %d", colls, err, cid1)
	}

	a.selectScope("coll", cid2, "Novela")
	wantC2 := fmt.Sprintf("C%d", cid2)
	if id, name := getSelected(); id != wantC2 || name != "Novela" {
		t.Fatalf("after selecting Novela: target = (%q, %q), want (%q, %q)", id, name, wantC2, "Novela")
	}

	st, body = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/save", poll.Token, map[string]any{
		"target": wantC1,
		"items": []map[string]any{
			{"itemType": "journalArticle", "title": "Paper explicit Poesía"},
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("save with explicit target status = %d body = %s", st, body)
	}
	explicitItem := itemByTitle(t, a.st, "Paper explicit Poesía")
	explicitID, err := a.st.ItemIDByKey(1, explicitItem.Key)
	if err != nil || explicitID == 0 {
		t.Fatalf("explicit item id = %d err = %v", explicitID, err)
	}
	colls, err = a.st.ItemCollections(explicitID)
	if err != nil || !slices.Contains(colls, cid1) || slices.Contains(colls, cid2) {
		t.Fatalf("explicit target item collections = %v, want only %d", colls, cid1)
	}

	a.selectScope("lib", store.CollUnfiled, tr(unfiledName))
	if id, _ := getSelected(); id != "L1" {
		t.Fatalf("after selecting Unfiled: target = %q, want L1", id)
	}
}
