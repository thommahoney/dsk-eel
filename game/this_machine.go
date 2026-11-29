package game

import (
	"fmt"
	"log/slog"
	"net"
	"slices"
)

// thisMachineFor returns the address to send to for a destination given as
// ip, and whether that is another address than ip.
//
// The unspecified address, 0.0.0.0 or ::, is no address in particular, and
// people give it to mean this machine. Linux delivers what is sent to it
// to the machine itself, but macOS fails every such send (seen on macOS
// 27) and Windows is documented to, and a failed frame is not reported.
// So on every system it is replaced by the loopback address of the same
// kind, 127.0.0.1 or ::1, which is this machine everywhere. That is a new
// slice each time, the caller's to keep. Every other address is returned
// as it is.
//
// --chromatik, --osc-dest and --ableton all go by this.
func thisMachineFor(ip net.IP) (net.IP, bool) {
	if !ip.IsUnspecified() {
		return ip, false
	}
	if ip.To4() != nil {
		return net.IPv4(127, 0, 0, 1), true
	}
	return slices.Clone(net.IPv6loopback), true
}

// logThisMachine says in the log that the destination set with flag was
// given as the unspecified address, and which address is sent to in its
// place. logger may be nil.
func logThisMachine(logger *slog.Logger, flag string, given, used fmt.Stringer) {
	if logger == nil {
		return
	}
	logger.Info("the unspecified address was given as a destination; sending to this machine instead",
		"flag", flag, "given", given.String(), "used", used.String())
}

// chromatikNamed is how an error names the Chromatik address: by given,
// the address --chromatik was set to, and the flag. When frames are sent
// to another address, dest, because given is the unspecified address, it
// names that as well: the log line that says so is at Info level, which a
// start without -v does not show.
func chromatikNamed(given, dest net.IP) string {
	if given.Equal(dest) {
		return fmt.Sprintf("%s (set with --chromatik)", dest)
	}
	return fmt.Sprintf("%s (set with --chromatik, and sent to as %s)", given, dest)
}
