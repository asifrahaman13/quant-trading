package models

import "testing"

func TestWatchlistCacheData_HasWatchlistTableSignal(t *testing.T) {
	t.Parallel()

	t.Run("nil", func(t *testing.T) {
		var d *WatchlistCacheData
		if d.HasWatchlistTableSignal() {
			t.Fatal("expected false")
		}
	})

	t.Run("raw_bos_only", func(t *testing.T) {
		d := &WatchlistCacheData{
			Symbol: "X",
			CHOCH:  &WatchlistCHOCHData{HasCHOCH: false, BOSLevels: []BOSLevel{{Index: 0}}},
		}
		if d.HasWatchlistTableSignal() {
			t.Fatal("expected false")
		}
	})

	t.Run("vp_fib_poi_only_no_choch", func(t *testing.T) {
		d := &WatchlistCacheData{
			VolumeProfile: &WatchlistVolumeProfileData{
				HasCHOCH: false,
				POIZone:  &WatchlistPOIZoneData{Low: 1, High: 2},
			},
		}
		if d.HasWatchlistTableSignal() {
			t.Fatal("VP POI without HasCHOCH must not publish")
		}
	})

	t.Run("vp_has_choch", func(t *testing.T) {
		d := &WatchlistCacheData{
			VolumeProfile: &WatchlistVolumeProfileData{HasCHOCH: true},
		}
		if !d.HasWatchlistTableSignal() {
			t.Fatal("expected true")
		}
	})

	t.Run("choch_validated", func(t *testing.T) {
		d := &WatchlistCacheData{
			CHOCH: &WatchlistCHOCHData{HasCHOCH: true},
		}
		if !d.HasWatchlistTableSignal() {
			t.Fatal("expected true")
		}
	})

	t.Run("fvg", func(t *testing.T) {
		d := &WatchlistCacheData{FVGs: []WatchlistFVGData{{GapTop: 2, GapBottom: 1}}}
		if !d.HasWatchlistTableSignal() {
			t.Fatal("expected true")
		}
	})
}
