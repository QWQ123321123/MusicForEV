package store

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"musicforev/internal/domain"
)

func tempLibrary(t testing.TB) *Store {
	t.Helper()
	st, err := Open(t.Context(), filepath.Join(t.TempDir(), "musicforev.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestDailyAndManualBackupRestore(t *testing.T) {
	ctx := t.Context()
	st := tempLibrary(t)
	tr := makeTrack("local", "a", "A & B", "Live", 180000)
	if err := st.SyncLocalTracks(ctx, []domain.Track{tr}); err != nil {
		t.Fatal(err)
	}
	if err := st.DailyBackup(ctx); err != nil {
		t.Fatal(err)
	}
	daily, err := filepath.Glob(filepath.Join(st.BackupDir(), "*-daily.json"))
	if err != nil || len(daily) != 1 {
		t.Fatalf("daily backup: %v %v", daily, err)
	}
	manual := filepath.Join(t.TempDir(), "manual.json")
	if _, err := st.ExportBackupFile(ctx, manual); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{daily[0], manual} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasSuffix(raw, []byte("\n")) || (bytes.Count(raw, []byte("\n")) == 1) != (path == daily[0]) {
			t.Fatalf("unexpected formatting in %s", path)
		}
		other := tempLibrary(t)
		if _, err := other.ImportBackupJSON(ctx, bytes.NewReader(raw)); err != nil {
			t.Fatal(err)
		}
		rows, err := other.GetTracksByKeys(ctx, []domain.TrackKey{tr.Key})
		if err != nil || rows[tr.Key].Title != tr.Title {
			t.Fatalf("restore %s: %v %v", path, rows, err)
		}
	}
}

func TestLockedArtworkSurvivesRescanRestoreRelink(t *testing.T) {
	st := tempLibrary(t)
	ctx := t.Context()
	tr := makeTrack("local", "a", "A", "B", 1000)
	const ref = "locked-1234567812345678.jpg"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(st.artworkDir, 0700))
	must(os.WriteFile(filepath.Join(st.artworkDir, "1234567812345678.jpg"), []byte("cover"), 0600))
	must(st.SyncLocalTracks(ctx, []domain.Track{tr}))
	must(st.SetArtwork(ctx, tr.Key, ref))
	check := func(k domain.TrackKey, want string) {
		t.Helper()
		rows, err := st.GetTracksByKeys(ctx, []domain.TrackKey{k})
		must(err)
		if rows[k].CoverRef != want {
			t.Fatalf("%s: %q want %q", k, rows[k].CoverRef, want)
		}
	}
	if ok, err := st.FillLocalCover(ctx, tr, "stale.png"); err != nil || ok {
		t.Fatal(ok, err)
	}
	tr.CoverRef = "scan.jpg"
	must(st.SyncLocalTracks(ctx, []domain.Track{tr}))
	check(tr.Key, ref)
	idx, err := st.LocalScanIndex(ctx)
	must(err)
	if idx[tr.Key].CoverRef != "scan.jpg" {
		t.Fatal("scan lost original art")
	}
	var buf bytes.Buffer
	_, err = st.ExportBackupJSON(ctx, &buf)
	must(err)
	must(st.SetArtwork(ctx, tr.Key, ""))
	check(tr.Key, "scan.jpg")
	_, err = st.ImportBackupJSON(ctx, bytes.NewReader(buf.Bytes()))
	must(err)
	check(tr.Key, ref)
	other := tempLibrary(t)
	_, err = other.ImportBackupJSON(ctx, &buf)
	must(err)
	rows, err := other.GetTracksByKeys(ctx, []domain.TrackKey{tr.Key})
	must(err)
	if rows[tr.Key].CoverRef != "scan.jpg" {
		t.Fatal("missing personal file should not hide automatic cover")
	}
	next := makeTrack("demo", "b", "A", "B", 1000)
	next.CoverRef = "next.jpg"
	must(st.RelinkTrack(ctx, tr.Key, next))
	check(next.Key, ref)
	must(st.SetArtwork(ctx, next.Key, ""))
	check(next.Key, "next.jpg")
}
func TestSnapshotRetentionAndProtectedImport(t *testing.T) {
	ctx := t.Context()
	st := tempLibrary(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	tr := makeTrack("demo", "song", "Song", "Artist", 10)
	tr.ExtraJSON = `{"albumId":"keep","token":"never-back-up","nested":{"password":"never-back-up"}}`
	must(st.UpsertCachedTracks(ctx, []domain.Track{tr}))
	now := time.Now().AddDate(0, 0, -10)
	for i := range 8 {
		must(st.snapshot(ctx, "daily", now.AddDate(0, 0, i)))
	}
	must(st.DailyBackup(ctx))
	must(st.DailyBackup(ctx))
	must(st.BackupBeforeUpdate(ctx))
	manual := filepath.Join(st.BackupDir(), "MusicForEV-backup-manual.json")
	must(os.WriteFile(manual, []byte("retain"), 0600))
	entries, err := os.ReadDir(st.BackupDir())
	must(err)
	if len(entries) != 8 {
		t.Fatal(len(entries))
	}
	oldest := filepath.Join(st.BackupDir(), entries[0].Name())
	raw, err := os.ReadFile(oldest)
	must(err)
	if bytes.Contains(raw, []byte("never-back-up")) || !bytes.Contains(raw, []byte("keep")) {
		t.Fatal("unexpected extra metadata")
	}
	_, err = st.ImportWithProtection(ctx, oldest)
	must(err)
	entries, err = os.ReadDir(st.BackupDir())
	must(err)
	if len(entries) != 8 {
		t.Fatal(len(entries))
	}
	_, err = os.Stat(manual)
	must(err)
	dst := tempLibrary(t)
	dst.backupDir = manual
	if _, err = dst.ImportWithProtection(ctx, filepath.Join(st.BackupDir(), entries[0].Name())); err == nil {
		t.Fatal("imported without protection")
	}
	rows, err := dst.GetTracksByKeys(ctx, []domain.TrackKey{tr.Key})
	must(err)
	if len(rows) != 0 {
		t.Fatal("protected import mutated DB after backup failure")
	}
}
func TestCheckpointRecoveryFallbackAndCleanExit(t *testing.T) {
	ctx := t.Context()
	st := openMemoryStore(t)
	s := domain.DefaultPlaybackSession()
	s.QueueKeys = []domain.TrackKey{"local:a"}
	s.CurrentIndex = 0
	s.PositionMS = 100
	check := func(want int64, recover bool) {
		t.Helper()
		got, ok, err := st.LoadRecoverableSession(ctx)
		if err != nil || got.PositionMS != want || ok != recover {
			t.Fatal(got, ok, err)
		}
	}
	if err := st.SavePlaybackSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	check(100, false)
	s.PositionMS = 200
	if err := st.SaveCheckpoint(ctx, s); err != nil {
		t.Fatal(err)
	}
	check(200, true)
	for _, raw := range []string{"broken", "{}", "null"} {
		if err := st.setKV(ctx, checkpointKey, raw); err != nil {
			t.Fatal(err)
		}
		check(100, false)
	}
	if err := st.SaveCheckpoint(ctx, s); err != nil {
		t.Fatal(err)
	}
	s.PositionMS = 300
	if err := st.SavePlaybackSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	check(300, false)
	if err := st.SaveCheckpoint(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCheckpoint(ctx, domain.DefaultPlaybackSession()); err != nil {
		t.Fatal(err)
	}
	got, recovered, err := st.LoadRecoverableSession(ctx)
	if err != nil || recovered || len(got.QueueKeys) != 0 {
		t.Fatalf("cleared queue restored stale tracks: %+v, recovered=%t, err=%v", got, recovered, err)
	}
}
func BenchmarkSQLite10K(b *testing.B) {
	st := tempLibrary(b)
	tracks := make([]domain.Track, 10000)
	reused := map[domain.TrackKey]bool{}
	for i := range tracks {
		tracks[i] = makeTrack("local", fmt.Sprint(i), fmt.Sprintf("Track%05d", i), "Artist", 1000)
		if i > 0 {
			reused[tracks[i].Key] = true
		}
	}
	if err := st.SyncLocalTracks(b.Context(), tracks); err != nil {
		b.Fatal(err)
	}
	b.Run("List", func(b *testing.B) {
		for b.Loop() {
			r, err := st.ListLibraryTracks(b.Context())
			if err != nil || len(r) != 10000 {
				b.Fatal(len(r), err)
			}
		}
	})
	b.Run("ExportBackup", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			summary, err := st.ExportBackupJSON(b.Context(), io.Discard)
			if err != nil || summary.Tracks != len(tracks) || summary.UserMeta != len(tracks) {
				b.Fatal(summary, err)
			}
		}
	})
	b.Run("AutomaticBackup", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			summary, err := st.exportBackupJSON(b.Context(), io.Discard, writeCompactBackupJSON)
			if err != nil || summary.Tracks != len(tracks) || summary.UserMeta != len(tracks) {
				b.Fatal(summary, err)
			}
		}
	})
	b.Run("OneChanged", func(b *testing.B) {
		for b.Loop() {
			tracks[0].DurationMS++
			if err := st.SyncIncremental(b.Context(), tracks, "", reused); err != nil {
				b.Fatal(err)
			}
		}
	})
}
