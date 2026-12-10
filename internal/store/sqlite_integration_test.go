//go:build integration && sqlite

package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/BonfireTrunk/lorvik/internal/domain"
	"github.com/BonfireTrunk/lorvik/internal/query"
)

// openSQLiteTestStore creates one file-backed database. An in-memory database
// would hide connection-pool and reopen failures that users of the default
// SQLite configuration can encounter.
func openSQLiteTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lorvik.sqlite")
	st, err := Open(t.Context(), "sqlite:"+path)
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	t.Cleanup(st.Close)
	if err := st.Migrate(t.Context()); err != nil {
		t.Fatalf("migrate SQLite: %v", err)
	}
	return st, path
}

func sqliteOrg(id domain.ID, name string) domain.Org {
	created := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	return domain.Org{ID: id, Name: name, Status: domain.RecordActive, CreatedAt: created, UpdatedAt: created}
}

func TestSQLitePersistsAcrossReopen(t *testing.T) {
	st, path := openSQLiteTestStore(t)
	want := sqliteOrg(1, "Persistent")
	if _, err := st.CreateOrg(t.Context(), want); err != nil {
		t.Fatalf("create org: %v", err)
	}
	st.Close()

	reopened, err := Open(t.Context(), "sqlite:"+path)
	if err != nil {
		t.Fatalf("reopen SQLite: %v", err)
	}
	t.Cleanup(reopened.Close)
	got, err := reopened.GetOrg(t.Context(), want.ID)
	if err != nil {
		t.Fatalf("get persisted org: %v", err)
	}
	if got.ID != want.ID || got.Name != want.Name || got.CreatedAt.Location() != time.UTC {
		t.Errorf("reopened org = %+v, want id %d, name %q and a UTC timestamp", got, want.ID, want.Name)
	}
}

func TestSQLiteNestedTransactionRollsBackAsOneUnit(t *testing.T) {
	st, _ := openSQLiteTestStore(t)
	errRollback := errors.New("roll back")
	err := st.WithTx(t.Context(), func(tx *Store) error {
		if _, err := tx.CreateOrg(t.Context(), sqliteOrg(2, "outer")); err != nil {
			return err
		}
		if err := tx.WithTx(t.Context(), func(nested *Store) error {
			_, err := nested.CreateOrg(t.Context(), sqliteOrg(3, "nested"))
			return err
		}); err != nil {
			return err
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatalf("transaction error = %v, want %v", err, errRollback)
	}
	for _, id := range []domain.ID{2, 3} {
		if _, err := st.GetOrg(t.Context(), id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("org %d after rollback error = %v, want ErrNotFound", id, err)
		}
	}
}

func TestSQLiteSnapshotStaysCoherentAndRejectsWrites(t *testing.T) {
	st, _ := openSQLiteTestStore(t)
	if _, err := st.CreateOrg(t.Context(), sqliteOrg(4, "before")); err != nil {
		t.Fatal(err)
	}
	writerDone := make(chan error, 1)
	err := st.WithSnapshot(t.Context(), func(snapshot *Store) error {
		first, err := snapshot.ListOrgs(t.Context())
		if err != nil {
			return err
		}
		if len(first) != 1 {
			t.Fatalf("first snapshot read has %d orgs, want 1", len(first))
		}
		go func() {
			_, err := st.CreateOrg(context.Background(), sqliteOrg(5, "after"))
			writerDone <- err
		}()
		if err := <-writerDone; err != nil {
			return err
		}
		second, err := snapshot.ListOrgs(t.Context())
		if err != nil {
			return err
		}
		if len(second) != len(first) {
			t.Errorf("snapshot changed from %d to %d orgs after a concurrent commit", len(first), len(second))
		}
		_, err = snapshot.CreateOrg(t.Context(), sqliteOrg(6, "forbidden"))
		if err == nil {
			t.Error("write through snapshot succeeded")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := st.GetOrg(t.Context(), 6); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("snapshot write persisted with error %v, want ErrNotFound", err)
	}
}

func TestSQLiteSerializesParallelWriters(t *testing.T) {
	st, _ := openSQLiteTestStore(t)
	const writers = 16
	errs := make(chan error, writers)
	var start sync.WaitGroup
	start.Add(1)
	for n := range writers {
		go func() {
			start.Wait()
			_, err := st.CreateOrg(context.Background(), sqliteOrg(domain.ID(100+n), "writer"+string(rune('A'+n))))
			errs <- err
		}()
	}
	start.Done()
	for range writers {
		if err := <-errs; err != nil {
			t.Errorf("parallel write: %v", err)
		}
	}
	orgs, err := st.ListOrgs(t.Context())
	if err != nil {
		t.Fatalf("list orgs: %v", err)
	}
	if len(orgs) != writers {
		t.Errorf("stored orgs = %d, want %d", len(orgs), writers)
	}
}

func TestSQLiteEventsHaveStableCommittedOrder(t *testing.T) {
	st, _ := openSQLiteTestStore(t)
	const orgID = domain.ID(200)
	if _, err := st.CreateOrg(t.Context(), sqliteOrg(orgID, "events")); err != nil {
		t.Fatal(err)
	}
	newEvent := func(id domain.ID) domain.Event {
		e, err := domain.NewEvent(id, orgID, nil, domain.EventCardUpdated,
			domain.ActorRef{Kind: domain.ActorUser, ID: 201},
			domain.Subject{Type: domain.SubjectCard, ID: 202, Number: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	for _, event := range []domain.Event{newEvent(203), newEvent(204)} {
		if err := st.AppendEvent(t.Context(), event); err != nil {
			t.Fatalf("append event: %v", err)
		}
	}
	first, remaining, err := st.ListEvents(t.Context(), orgID, query.EventFilter{Limit: 1, Limited: query.LimitedReach{All: true}})
	if err != nil || len(first) != 1 || remaining != 1 || first[0].Xid == 0 {
		t.Fatalf("first event page = %+v, remaining %d, %v", first, remaining, err)
	}
	next, remaining, err := st.ListEvents(t.Context(), orgID, query.EventFilter{
		After: query.EventPosition{Xid: first[0].Xid, ID: first[0].ID}, Limit: 1, Limited: query.LimitedReach{All: true},
	})
	if err != nil || len(next) != 1 || next[0].ID != 204 || next[0].Xid <= first[0].Xid || remaining != 0 {
		t.Errorf("second event page = %+v, remaining %d, %v", next, remaining, err)
	}
}
