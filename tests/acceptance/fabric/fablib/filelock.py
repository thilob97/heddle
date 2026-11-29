"""Plattformgleiche Dateisperre für das eingefrorene Orakel.

Unix nutzt ``fcntl.flock``; Windows kennt das nicht und sperrt Byte 0 der
Datei über ``msvcrt.locking``. Beide Varianten sind nicht blockierend
(``try_lock``) oder blockierend (``lock``) nutzbar.
"""
import errno
import os
import time

WINDOWS = os.name == "nt"

if WINDOWS:
    import msvcrt
else:
    import fcntl

# Windows sperrt wie heddle (internal/filelock) das Byte 64, nicht Byte 0:
# gesperrte Bytes sind dort auch nicht lesbar, Besitzdateien tragen ihre PID
# aber ab Byte 0. Jenseits des Dateiendes zu sperren ist erlaubt.
LOCK_OFFSET = 64

# Windows meldet eine belegte Sperre als EACCES bzw. WinError 33/36.
_BUSY_ERRNOS = (errno.EACCES, errno.EAGAIN, errno.EDEADLK)
_BUSY_WINERRORS = (33, 36)


def _busy(exc):
    return exc.errno in _BUSY_ERRNOS or getattr(exc, "winerror", None) in _BUSY_WINERRORS


def try_lock(fd):
    """Exklusive Sperre ohne Warten; False, wenn sie belegt ist."""
    if WINDOWS:
        os.lseek(fd, LOCK_OFFSET, os.SEEK_SET)
        try:
            msvcrt.locking(fd, msvcrt.LK_NBLCK, 1)
        except OSError as exc:
            if _busy(exc):
                return False
            raise
        return True
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError as exc:
        if _busy(exc):
            return False
        raise
    return True


def lock(fd):
    """Exklusive Sperre; wartet, bis sie frei ist."""
    if WINDOWS:
        while not try_lock(fd):
            time.sleep(0.05)
        return
    fcntl.flock(fd, fcntl.LOCK_EX)


def unlock(fd):
    if WINDOWS:
        os.lseek(fd, LOCK_OFFSET, os.SEEK_SET)
        try:
            msvcrt.locking(fd, msvcrt.LK_UNLCK, 1)
        except OSError as exc:
            if exc.errno not in (errno.EACCES, errno.EBADF):
                raise
        return
    fcntl.flock(fd, fcntl.LOCK_UN)
