package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yaad-index/yaadegar/internal/api/gen"
	"github.com/yaad-index/yaadegar/internal/storage"
)

func (h *harness) deleteList(listID string) (*http.Response, []byte) {
	h.t.Helper()
	return h.req(http.MethodDelete, "/api/v1/lists/"+listID, h.ownerHost(), h.ownerToken(), nil)
}

func (h *harness) deleteItem(itemID string) {
	h.t.Helper()
	resp, body := h.req(http.MethodDelete, "/api/v1/items/"+itemID, h.ownerHost(), h.ownerToken(), nil)
	require.Equal(h.t, http.StatusNoContent, resp.StatusCode, "body: %s", body)
}

// A list that still has items is not deleted (#487): deleting it used to remove
// the list and leave its items, and the reservations on them, where nothing could
// reach them. The refusal has to leave everything as it was, and an archived item
// counts, because its row would be stranded just the same.
func TestDeletingAListThatHasItemsIsRefused(t *testing.T) {
	h := newHarness(t)
	list := h.createList("Birthday")
	reserved := h.createItem(*list.Id, "Reserved item", 1)
	archived := h.createItem(*list.Id, "Archived item", 1)
	require.Equal(t, http.StatusCreated, h.reserveAs(*list.ShareSlug, *reserved.Id, "giver@example.com").StatusCode)
	resp, _ := h.archive(*archived.Id)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	resp, body := h.deleteList(*list.Id)
	require.Equal(t, http.StatusConflict, resp.StatusCode, "body: %s", body)
	assert.Contains(t, string(body), "active to false", "the refusal names the way to hide the list instead")

	resp, body = h.req(http.MethodGet, "/api/v1/lists/"+*list.Id, h.ownerHost(), h.ownerToken(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, "the list is still there")
	assert.Equal(t, 2, *decode[gen.List](t, body).ItemCount, "both items still on it")
	assert.Equal(t, *reserved.Id, *h.ownerItem(*list.Id, *reserved.Id).Id)
	assert.Equal(t, []storage.ReservationState{storage.StateActive}, h.reservationStates(*reserved.Id),
		"the giver's reservation is untouched")

	// Only the archived item left: still refused.
	h.deleteItem(*reserved.Id)
	resp, body = h.deleteList(*list.Id)
	require.Equal(t, http.StatusConflict, resp.StatusCode, "an archived item still counts; body: %s", body)

	// Empty: deleted.
	h.deleteItem(*archived.Id)
	resp, body = h.deleteList(*list.Id)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, "body: %s", body)
	resp, _ = h.req(http.MethodGet, "/api/v1/lists/"+*list.Id, h.ownerHost(), h.ownerToken(), nil)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}
