// Package delegate trägt den einen Sentinel, mit dem heddle einen Aufruf an
// die Python-CLI übergibt. Er liegt in einem Blatt-Paket, damit sowohl die
// Ablage als auch das JSON-Paket ihn nutzen können, ohne einander zu kennen.
package delegate

import "errors"

// Err meldet, dass die Python-CLI den Aufruf übernehmen soll.
var Err = errors.New("an die Python-CLI übergeben")
