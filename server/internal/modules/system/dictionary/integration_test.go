package dictionary

import (
	"net/http"
	"sync/atomic"
	"testing"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/testutil"
)

type testIDs struct{ next atomic.Int64 }

func (i *testIDs) NextID() (int64, error) { return i.next.Add(1), nil }

func TestPostgresDictionaryTypesItemsAndCascade(t *testing.T) {
	pool := testutil.NewPostgres(t)
	svc := New(store.New(pool), nil, new(testIDs))
	ctx := t.Context()
	first, err := svc.CreateType(ctx, TypeInput{Name: ptr("First"), Code: ptr("first"), Desc: ptr("Description")})
	if err != nil || first.Status != 1 || !first.Desc.Valid {
		t.Fatalf("created type = %+v, %v", first, err)
	}
	second, err := svc.CreateType(ctx, TypeInput{Name: ptr("Second"), Code: ptr("second"), Status: ptr(int32(0))})
	if err != nil || second.Status != 0 {
		t.Fatalf("created type = %+v, %v", second, err)
	}
	_, err = svc.CreateType(ctx, TypeInput{Name: ptr("Duplicate"), Code: ptr("first")})
	checkStatus(t, err, http.StatusConflict)
	_, err = svc.UpdateType(ctx, second.ID, TypeInput{Code: ptr("first")})
	checkStatus(t, err, http.StatusConflict)
	updated, err := svc.UpdateType(ctx, first.ID, TypeInput{Name: ptr("Renamed"), Desc: ptr("")})
	if err != nil || updated.Name != "Renamed" || updated.Code != first.Code || updated.Desc != first.Desc {
		t.Fatalf("partial type update = %+v, %v", updated, err)
	}
	makeItem := func(typeID int64, val string, order int32) (db.DictItem, error) {
		return svc.CreateItem(ctx, ItemInput{DictTypeID: &typeID, Label: ptr(val), Value: ptr(val), Order: &order})
	}
	late, err := makeItem(first.ID, "late", 5)
	if err != nil {
		t.Fatal(err)
	}
	early, err := makeItem(first.ID, "early", -1)
	if err != nil {
		t.Fatal(err)
	}
	tied, err := makeItem(first.ID, "tied", -1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = makeItem(first.ID, "early", 0)
	checkStatus(t, err, http.StatusConflict)
	duplicate, err := makeItem(second.ID, "early", 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = makeItem(999, "missing-parent", 0)
	checkStatus(t, err, http.StatusNotFound)
	_, err = svc.UpdateItem(ctx, duplicate.ID, ItemInput{DictTypeID: &first.ID})
	checkStatus(t, err, http.StatusConflict)
	_, err = svc.UpdateItem(ctx, tied.ID, ItemInput{DictTypeID: ptr(int64(999))})
	checkStatus(t, err, http.StatusNotFound)
	typ, items, err := svc.TypeWithItems(ctx, first.Code)
	if err != nil || typ.ID != first.ID || len(items) != 3 || items[0].ID != early.ID || items[1].ID != tied.ID || items[2].ID != late.ID {
		t.Fatalf("type and ordered items = %+v %+v, %v", typ, items, err)
	}
	moved, err := svc.UpdateItem(ctx, tied.ID, ItemInput{DictTypeID: &second.ID, Status: ptr(int32(0)), CSSClass: ptr("muted")})
	if err != nil || moved.DictTypeID != second.ID || moved.Status != 0 || moved.Order.Int32 != -1 || moved.CssClass.String != "muted" {
		t.Fatalf("moved = %+v, %v", moved, err)
	}
	if err := svc.DeleteItem(ctx, duplicate.ID); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, svc.DeleteItem(ctx, duplicate.ID), http.StatusNotFound)
	if err := svc.DeleteType(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	items, err = svc.Items(ctx, second.ID)
	if err != nil || len(items) != 0 {
		t.Fatalf("items after cascade = %+v, %v", items, err)
	}
	_, err = svc.UpdateItem(ctx, moved.ID, ItemInput{Label: ptr("removed")})
	checkStatus(t, err, http.StatusNotFound)
	checkStatus(t, svc.DeleteType(ctx, second.ID), http.StatusNotFound)
}
