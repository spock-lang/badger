package badger

import (
	"testing"
)

// TestDropPrefixRemovesDeletedAndHistoricalVersions verifies that DropPrefix
// actually drops all keys (including tombstones and historical versions) under
// a prefix even when the latest version of every key under that prefix is
// deleted. Previously filterPrefixesToDrop opened an iterator with
// AllVersions=false, causing DropPrefix to silently no-op and leave old
// versions readable via AllVersions iterators or historical ManagedDB reads.
func TestDropPrefixRemovesDeletedAndHistoricalVersions(t *testing.T) {
	t.Run("ManagedDB", func(t *testing.T) {
		opts := DefaultOptions("").WithInMemory(true).WithLogger(nil)
		db, err := OpenManaged(opts)
		if err != nil {
			t.Fatalf("OpenManaged: %v", err)
		}
		defer db.Close()

		// Write key at ts=1, then delete at ts=2.
		txn1 := db.NewTransactionAt(1, true)
		if err := txn1.Set([]byte("tenant1/secret"), []byte("pii-data")); err != nil {
			t.Fatal(err)
		}
		if err := txn1.CommitAt(1, nil); err != nil {
			t.Fatal(err)
		}

		txn2 := db.NewTransactionAt(2, true)
		if err := txn2.Delete([]byte("tenant1/secret")); err != nil {
			t.Fatal(err)
		}
		if err := txn2.CommitAt(2, nil); err != nil {
			t.Fatal(err)
		}

		// Drop the entire "tenant1/" prefix.
		if err := db.DropPrefix([]byte("tenant1/")); err != nil {
			t.Fatalf("DropPrefix: %v", err)
		}

		// Historical read at ts=1 MUST NOT still find the dropped key!
		rtxn := db.NewTransactionAt(1, false)
		defer rtxn.Discard()
		if item, err := rtxn.Get([]byte("tenant1/secret")); err == nil {
			val, _ := item.ValueCopy(nil)
			t.Fatalf("DropPrefix silently skipped prefix: historical read at ts=1 still returned %q=%q", item.Key(), val)
		}
	})

	t.Run("AllVersions", func(t *testing.T) {
		opts := DefaultOptions("").WithInMemory(true).WithLogger(nil).WithNumVersionsToKeep(10)
		db, err := Open(opts)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer db.Close()

		if err := db.Update(func(txn *Txn) error {
			return txn.Set([]byte("tenant1/k"), []byte("secret"))
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.Update(func(txn *Txn) error {
			return txn.Delete([]byte("tenant1/k"))
		}); err != nil {
			t.Fatal(err)
		}

		if err := db.DropPrefix([]byte("tenant1/")); err != nil {
			t.Fatalf("DropPrefix: %v", err)
		}

		err = db.View(func(txn *Txn) error {
			iopt := DefaultIteratorOptions
			iopt.Prefix = []byte("tenant1/")
			iopt.AllVersions = true
			it := txn.NewIterator(iopt)
			defer it.Close()
			for it.Rewind(); it.Valid(); it.Next() {
				t.Fatalf("DropPrefix silently skipped prefix: AllVersions iterator still found key %q (ver=%d, deleted=%v)",
					it.Item().Key(), it.Item().Version(), it.Item().IsDeletedOrExpired())
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
