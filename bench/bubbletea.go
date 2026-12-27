// Package bench compares kTerminalUI with other libraries. It is a module of its
// own so that the library itself stays free of dependencies.
package bench

import (
	"io"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

// Bubble Tea draws from a timer, so it cannot be measured from the outside. These
// give access to its renderer, which is the very code that the timer runs.

//go:linkname newCursedRenderer charm.land/bubbletea/v2.newCursedRenderer
func newCursedRenderer(w io.Writer, env []string, width, height int) unsafe.Pointer

//go:linkname teaStart charm.land/bubbletea/v2.(*cursedRenderer).start
func teaStart(r unsafe.Pointer)

//go:linkname teaColorProfile charm.land/bubbletea/v2.(*cursedRenderer).setColorProfile
func teaColorProfile(r unsafe.Pointer, p colorprofile.Profile)

//go:linkname teaRender charm.land/bubbletea/v2.(*cursedRenderer).render
func teaRender(r unsafe.Pointer, v tea.View)

//go:linkname teaFlush charm.land/bubbletea/v2.(*cursedRenderer).flush
func teaFlush(r unsafe.Pointer, closing bool) (bool, error)
