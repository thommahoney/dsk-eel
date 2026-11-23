package game

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// expectThisMachineLog fails unless log says, once for each entry of want
// and at Info level, that a destination given as the unspecified address is
// sent to as this machine, and says it of no other destination. An entry
// is the end of the line as the text handler writes it, such as
// "flag=--chromatik given=0.0.0.0 used=127.0.0.1".
func expectThisMachineLog(t *testing.T, log string, want ...string) {
	t.Helper()
	var got []string
	for _, line := range strings.Split(log, "\n") {
		i := strings.Index(line, " flag=")
		if i < 0 {
			continue
		}
		if !strings.Contains(line[:i], "level=INFO") {
			t.Errorf("a destination's replacement is not logged at Info level: %q", line)
		}
		if !strings.Contains(line[:i], "sending to this machine instead") {
			t.Errorf("the line for a destination's replacement does not say what is done: %q", line)
		}
		got = append(got, line[i+1:])
	}
	want = slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the log says of replaced destinations %q, want %q; the log is %q", got, want, log)
	}
}

// listenLoopbackOf returns a socket on a port of the loopback address ip,
// 127.0.0.1 or ::1, that is closed when the test ends. Without an IPv6
// loopback on this machine a test that asks for ::1 is skipped.
func listenLoopbackOf(t *testing.T, ip net.IP) *net.UDPConn {
	t.Helper()
	if ip.To4() != nil {
		return listenLoopback(t)
	}
	conn, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.IPv6loopback})
	if err != nil {
		t.Skipf("no IPv6 loopback here: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// unspecifiedName is a host name for 0.0.0.0 wherever names are looked up
// by the system's C library, which reads it as a number: on macOS always,
// and on Linux when Go is told to use that resolver (GODEBUG=netdns=cgo).
// Go's own resolver, the usual one on Linux, knows no host of that name
// and does not ask the network for one.
const unspecifiedName = "0"

// skipUnlessNamed skips the test on a machine where unspecifiedName does
// not stand for 0.0.0.0 and nothing else.
func skipUnlessNamed(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, unspecifiedName)
	if err != nil {
		t.Skipf("the host name %q is not known here: %v", unspecifiedName, err)
	}
	for _, addr := range addrs {
		if !addr.IP.IsUnspecified() || addr.IP.To4() == nil {
			t.Skipf("the host name %q stands for %v here, not for 0.0.0.0", unspecifiedName, addrs)
		}
	}
}

// sameBytes reports whether a and b are the same bytes. net.IP's Equal
// takes the 4 byte and the 16 byte form of an address for the same, which
// would not show that a slice was written to or swapped for another form.
func sameBytes(a, b net.IP) bool {
	return string(a) == string(b)
}

// The unspecified address, in every form it can be held in, is replaced by
// the loopback address of its own kind, and nothing else is replaced: not
// an address that only starts with zeros, and not broadcast. The address
// handed in is not written to, and the one handed back in its place is the
// caller's own: writing to it changes no address of the net package.
func TestThisMachineFor(t *testing.T) {
	cases := []struct {
		name string
		ip   net.IP
		// want is the address to send to; nil means ip itself.
		want net.IP
	}{
		{"0.0.0.0", net.ParseIP("0.0.0.0"), net.ParseIP("127.0.0.1")},
		{"0.0.0.0 held in four bytes", net.ParseIP("0.0.0.0").To4(), net.ParseIP("127.0.0.1")},
		{"0.0.0.0 written as an IPv6 address", net.ParseIP("::ffff:0.0.0.0"), net.ParseIP("127.0.0.1")},
		{"::", net.ParseIP("::"), net.ParseIP("::1")},
		{"loopback", net.ParseIP("127.0.0.1"), nil},
		{"another loopback address", net.ParseIP("127.0.0.2"), nil},
		{"IPv6 loopback", net.ParseIP("::1"), nil},
		{"another machine", net.ParseIP("10.0.0.5"), nil},
		{"another machine over IPv6", net.ParseIP("fd00::5"), nil},
		{"broadcast", net.ParseIP("255.255.255.255"), nil},
		{"an address that only starts with zeros", net.ParseIP("0.0.0.1"), nil},
		{"an IPv6 address that only starts with zeros", net.ParseIP("::2"), nil},
		{"no address", nil, nil},
		{"not an address", net.IP("127.0.0.1"), nil},
	}
	for _, c := range cases {
		before := slices.Clone(c.ip)
		got, replaced := thisMachineFor(c.ip)
		if !sameBytes(c.ip, before) {
			t.Errorf("%s: the address handed in was changed from %v to %v", c.name, before, c.ip)
		}
		if c.want == nil {
			if replaced || !sameBytes(got, before) {
				t.Errorf("%s: got % x and replaced=%v, want the address as it was, % x", c.name, []byte(got), replaced, []byte(before))
			}
			continue
		}
		if !replaced || !got.Equal(c.want) {
			t.Errorf("%s: got %v and replaced=%v, want %v", c.name, got, replaced, c.want)
		}
		if (got.To4() == nil) != (before.To4() == nil) {
			t.Errorf("%s: %v is replaced by %v, which is not of the same kind", c.name, before, got)
		}
		for i := range got {
			got[i] = 0xee
		}
	}
	// The addresses the net package hands out are shared by the whole
	// program.
	if !net.IPv4zero.Equal(net.ParseIP("0.0.0.0")) || !net.IPv6unspecified.Equal(net.ParseIP("::")) || !net.IPv6loopback.Equal(net.ParseIP("::1")) {
		t.Errorf("one of the net package's own addresses was changed: %v, %v, %v", net.IPv4zero, net.IPv6unspecified, net.IPv6loopback)
	}
}

// An error names the Chromatik address as --chromatik was given it. Only
// when frames go to another address is that one named too, and for every
// other destination the text is what it was before there was a replacement.
func TestChromatikNamed(t *testing.T) {
	for _, c := range []struct {
		given, dest net.IP
		want        string
	}{
		{net.ParseIP("10.0.0.5"), net.ParseIP("10.0.0.5"), "10.0.0.5 (set with --chromatik)"},
		{net.ParseIP("127.0.0.1").To4(), net.ParseIP("127.0.0.1"), "127.0.0.1 (set with --chromatik)"},
		{net.ParseIP("::1"), net.ParseIP("::1"), "::1 (set with --chromatik)"},
		{net.ParseIP("fd00::5"), net.ParseIP("fd00::5"), "fd00::5 (set with --chromatik)"},
		{net.ParseIP("0.0.0.0"), net.ParseIP("127.0.0.1"), "0.0.0.0 (set with --chromatik, and sent to as 127.0.0.1)"},
		{net.ParseIP("::ffff:0.0.0.0"), net.ParseIP("127.0.0.1"), "0.0.0.0 (set with --chromatik, and sent to as 127.0.0.1)"},
		{net.ParseIP("::"), net.ParseIP("::1"), ":: (set with --chromatik, and sent to as ::1)"},
	} {
		if got := chromatikNamed(c.given, c.dest); got != c.want {
			t.Errorf("chromatikNamed(%v, %v) = %q, want %q", c.given, c.dest, got, c.want)
		}
	}
}

// A start that is refused after the unspecified address was replaced says
// what --chromatik was given, not only the address put in its place, which
// nobody typed. The log has said what is used before the refusal. The
// start with :: and an IPv4 --listen is refused on every machine.
func TestRefusalNamesTheChromatikAddressAsGiven(t *testing.T) {
	for _, c := range []struct {
		listenSubnet string
		dest         net.IP
		needsIPv6    bool
		wantErr      string
		wantLog      string
	}{
		{"127.0.0.1/24", net.ParseIP("::"), false,
			"the Chromatik address :: (set with --chromatik, and sent to as ::1) and the local address 127.0.0.1 (the one in the listen subnet 127.0.0.1/24, set with --listen) must both be IPv4 or both be IPv6",
			"flag=--chromatik given=:: used=::1"},
		{"::1/128", net.ParseIP("0.0.0.0"), true,
			"the Chromatik address 0.0.0.0 (set with --chromatik, and sent to as 127.0.0.1) and the local address ::1 (the one in the listen subnet ::1/128, set with --listen) must both be IPv4 or both be IPv6",
			"flag=--chromatik given=0.0.0.0 used=127.0.0.1"},
	} {
		t.Run(fmt.Sprintf("--listen %s --chromatik %v", c.listenSubnet, c.dest), func(t *testing.T) {
			if c.needsIPv6 && !hasIPv6Loopback(t) {
				t.Skip("this machine has no ::1 address")
			}
			var log bytes.Buffer
			cfg := chromatikConfig(c.listenSubnet, c.dest)
			cfg.Logger = slog.New(slog.NewTextHandler(&log, nil))
			chromatik, err := initChromatikForTest(t, cfg)
			if err == nil {
				t.Fatalf("no error; frames go from %v to %v", chromatik.ArtNetConnection.LocalAddr(), chromatik.ArtNetNode)
			}
			if err.Error() != c.wantErr {
				t.Errorf("the error is\n  %v\nwant\n  %s", err, c.wantErr)
			}
			expectThisMachineLog(t, log.String(), c.wantLog)
		})
	}
}

// A start with the unspecified address for --chromatik or --osc-dest is a
// start for this machine, on every system. Frames are addressed to the
// loopback address of the same kind and come from it, OSC goes to the
// loopback address of its own kind, and an OSC message that is sent
// arrives at a socket listening there. That holds for --osc-dest as a host
// name for the address too, where there is one: see unspecifiedName.
// Without --osc-dest, OSC follows the address frames go to. The log says
// once, for each flag that was given the unspecified address, what is used
// in its place, and nothing of the kind for a flag that was not. The
// configuration is left as it was given, and a start without a logger
// works the same.
//
// That a frame arrives as well is checked where the Art-Net port can be
// taken: see TestFramesForTheUnspecifiedAddressReachThisMachine.
func TestUnspecifiedDestinationIsThisMachine(t *testing.T) {
	lo4, lo6 := net.ParseIP("127.0.0.1"), net.ParseIP("::1")
	const chromatik4 = "flag=--chromatik given=0.0.0.0 used=127.0.0.1"
	const chromatik6 = "flag=--chromatik given=:: used=::1"
	const osc4 = "flag=--osc-dest given=0.0.0.0 used=127.0.0.1"
	const osc6 = "flag=--osc-dest given=:: used=::1"
	cases := []struct {
		name         string
		listenSubnet string
		dest         net.IP // --chromatik
		oscDest      string // --osc-dest; empty is the flag left out
		wantArtNet   net.IP
		wantOSC      net.IP
		wantLog      []string
	}{
		{"--chromatik 0.0.0.0", "", net.ParseIP("0.0.0.0"), "", lo4, lo4, []string{chromatik4}},
		{"--chromatik 0.0.0.0 held in four bytes", "", net.ParseIP("0.0.0.0").To4(), "", lo4, lo4, []string{chromatik4}},
		{"--chromatik 0.0.0.0 with a loopback --listen", "127.0.0.1/24", net.ParseIP("0.0.0.0"), "", lo4, lo4, []string{chromatik4}},
		{"--chromatik 0.0.0.0 --osc-dest 127.0.0.1", "", net.ParseIP("0.0.0.0"), "127.0.0.1", lo4, lo4, []string{chromatik4}},
		{"--chromatik 0.0.0.0 --osc-dest 0.0.0.0", "", net.ParseIP("0.0.0.0"), "0.0.0.0", lo4, lo4, []string{chromatik4, osc4}},
		{"--chromatik 0.0.0.0 --osc-dest ::", "", net.ParseIP("0.0.0.0"), "::", lo4, lo6, []string{chromatik4, osc6}},
		{"--chromatik ::", "", net.ParseIP("::"), "", lo6, lo6, []string{chromatik6}},
		{"--chromatik :: with a loopback --listen", "::1/128", net.ParseIP("::"), "", lo6, lo6, []string{chromatik6}},
		{"--chromatik :: --osc-dest 0.0.0.0", "", net.ParseIP("::"), "0.0.0.0", lo6, lo4, []string{chromatik6, osc4}},
		{"--osc-dest 0.0.0.0", "", net.ParseIP("127.0.0.1"), "0.0.0.0", lo4, lo4, []string{osc4}},
		{"--osc-dest 0.0.0.0 written as an IPv6 address", "", net.ParseIP("127.0.0.1"), "::ffff:0.0.0.0", lo4, lo4, []string{osc4}},
		{"--osc-dest ::", "", net.ParseIP("127.0.0.1"), "::", lo4, lo6, []string{osc6}},
		{"--osc-dest as a host name for 0.0.0.0", "", net.ParseIP("127.0.0.1"), unspecifiedName, lo4, lo4, []string{osc4}},
		{"--chromatik 127.0.0.1", "", net.ParseIP("127.0.0.1"), "", lo4, lo4, nil},
		{"--chromatik 127.0.0.1 --osc-dest 127.0.0.1", "127.0.0.1/24", net.ParseIP("127.0.0.1"), "127.0.0.1", lo4, lo4, nil},
		{"--chromatik ::1", "", net.ParseIP("::1"), "", lo6, lo6, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if (c.wantArtNet.To4() == nil || c.wantOSC.To4() == nil) && !hasIPv6Loopback(t) {
				t.Skip("this machine has no ::1 address")
			}
			if c.oscDest == unspecifiedName {
				skipUnlessNamed(t)
			}
			listener := listenLoopbackOf(t, c.wantOSC)
			port := listener.LocalAddr().(*net.UDPAddr).Port
			wantOSC := net.JoinHostPort(c.wantOSC.String(), strconv.Itoa(port))
			given := slices.Clone(c.dest)

			for _, logged := range []bool{true, false} {
				var log bytes.Buffer
				cfg := chromatikConfig(c.listenSubnet, c.dest)
				cfg.OscDest = c.oscDest
				cfg.OscPort = port
				if logged {
					cfg.Logger = slog.New(slog.NewTextHandler(&log, nil))
				}
				chromatik, err := initChromatikForTest(t, cfg)
				if err != nil {
					t.Fatalf("logger %v: InitChromatik: %v", logged, err)
				}

				if node := chromatik.ArtNetNode; !node.IP.Equal(c.wantArtNet) || node.Port != testArtNetPort {
					t.Errorf("logger %v: frames are addressed to %v, want %v port %d", logged, node, c.wantArtNet, testArtNetPort)
				}
				if local := chromatik.ArtNetConnection.LocalAddr().(*net.UDPAddr); !local.IP.Equal(c.wantArtNet) {
					t.Errorf("logger %v: frames come from %v, want %v", logged, local, c.wantArtNet)
				}
				if got := chromatik.OscClient.dest.String(); got != wantOSC {
					t.Errorf("logger %v: OSC goes to %s, want %s", logged, got, wantOSC)
				}
				if err := chromatik.OscSend("/lx/mixer/channel/1/fader", 1); err != nil {
					t.Fatalf("logger %v: OscSend: %v", logged, err)
				}
				expectOSC(t, listener, []byte("/lx/mixer/channel/1/fader\x00\x00\x00,f\x00\x00\x3f\x80\x00\x00"))

				if logged {
					expectThisMachineLog(t, log.String(), c.wantLog...)
				}
				if !sameBytes(cfg.ArtNetDest, given) || cfg.OscDest != c.oscDest {
					t.Errorf("logger %v: the configuration was changed: --chromatik is now %v, was %v, and --osc-dest is now %q, was %q",
						logged, cfg.ArtNetDest, given, cfg.OscDest, c.oscDest)
				}
			}
		})
	}
}

// A frame for the unspecified address really arrives on this machine, at
// whoever has the Art-Net port there, for each kind of address and with
// and without a loopback --listen. 0.0.0.0 in its usual form is tried in
// TestInitChromatikWithoutListenSubnet and
// TestInitChromatikAcceptsLoopbackListenWithLocalDestination.
func TestFramesForTheUnspecifiedAddressReachThisMachine(t *testing.T) {
	lo4 := net.ParseIP("127.0.0.1")
	expectSentTo(t, "", net.ParseIP("0.0.0.0").To4(), lo4, lo4)
	expectSentTo(t, "127.0.0.1/8", net.ParseIP("0.0.0.0").To4(), lo4, lo4)
	if !hasIPv6Loopback(t) {
		t.Log("this machine has no ::1 address, so :: is not tried")
		return
	}
	lo6 := net.ParseIP("::1")
	expectSentTo(t, "", net.ParseIP("::"), lo6, lo6)
	expectSentTo(t, "::1/128", net.ParseIP("::"), lo6, lo6)
}

// Whatever --listen is, a start with the unspecified address is the start
// with the loopback address of the same kind in its place: the same two
// sockets' addresses, or the same refusal word for word but for how it
// names the Chromatik address, which is as it was given: see
// chromatikNamed. So the unspecified address goes through every check the
// loopback address does, and through no other. The log says what is used
// in its place whether or not the start is then refused. Nothing is sent
// here, and it does not matter which of these starts this machine refuses.
func TestUnspecifiedChromatikStartsAsLoopbackDoes(t *testing.T) {
	listens := []string{"", "127.0.0.1/24", "::1/128", "192.0.2.0/24", "banana"}
	for _, own := range ownAddresses(t) {
		if own.To4() != nil {
			listens = append(listens, own.String()+"/32")
		} else {
			listens = append(listens, own.String()+"/128")
		}
	}
	pairs := []struct{ unspecified, loopback string }{
		{"0.0.0.0", "127.0.0.1"},
		{"::", "::1"},
	}
	for _, listen := range listens {
		for _, pair := range pairs {
			t.Run(fmt.Sprintf("--listen %q --chromatik %s", listen, pair.unspecified), func(t *testing.T) {
				start := func(dest string) (started, log string, err error) {
					var buf bytes.Buffer
					cfg := chromatikConfig(listen, net.ParseIP(dest))
					cfg.OscDest = ""
					cfg.Logger = slog.New(slog.NewTextHandler(&buf, nil))
					chromatik, err := initChromatikForTest(t, cfg)
					if err != nil {
						return "", buf.String(), err
					}
					return fmt.Sprintf("frames from %v to %v, OSC to %v",
						chromatik.ArtNetConnection.LocalAddr().(*net.UDPAddr).IP, chromatik.ArtNetNode, chromatik.OscClient.dest), buf.String(), nil
				}
				got, gotLog, gotErr := start(pair.unspecified)
				want, wantLog, wantErr := start(pair.loopback)
				expectThisMachineLog(t, gotLog, fmt.Sprintf("flag=--chromatik given=%s used=%s", pair.unspecified, pair.loopback))
				expectThisMachineLog(t, wantLog)
				wantText := strings.ReplaceAll(fmt.Sprint(wantErr),
					"the Chromatik address "+pair.loopback+" (set with --chromatik)",
					"the Chromatik address "+pair.unspecified+" (set with --chromatik, and sent to as "+pair.loopback+")")
				if fmt.Sprint(gotErr) != wantText {
					t.Fatalf("with %s the start gives the error\n  %v\nand with %s\n  %v\nso the first should be\n  %s", pair.unspecified, gotErr, pair.loopback, wantErr, wantText)
				}
				if got != want {
					t.Errorf("with %s the start gives %s, and with %s it gives %s", pair.unspecified, got, pair.loopback, want)
				}
				if gotErr != nil {
					t.Logf("both are refused: %v", gotErr)
				} else {
					t.Logf("both start: %s", want)
				}
			})
		}
	}
}
