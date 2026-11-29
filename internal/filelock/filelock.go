// Package filelock hält die plattformgleiche Dateisperre für heddle:
// flock auf Unix, LockFileEx auf Windows.
package filelock

import "os"

// lockOffset ist das gesperrte Byte auf Windows. Nicht Byte 0, weil
// LockFileEx fremden Prozessen auch das *Lesen* der gesperrten Bytes
// verweigert: Besitzdateien (verify-runs/run-<id>.lock) tragen ihre PID ab
// Byte 0 und müssen lesbar bleiben. Jenseits des Dateiendes zu sperren ist
// ausdrücklich erlaubt. Unix sperrt die ganze Datei per flock.
const lockOffset = 64

// TryLock versucht die exklusive Sperre ohne Warten. ok ist false, wenn ein
// anderer Prozess sie hält; err nur bei echten Fehlern.
func TryLock(file *os.File) (ok bool, err error) { return tryLock(file) }

// Lock wartet, bis die exklusive Sperre frei ist.
func Lock(file *os.File) error { return lock(file) }

// Unlock gibt die Sperre frei.
func Unlock(file *os.File) { unlock(file) }
