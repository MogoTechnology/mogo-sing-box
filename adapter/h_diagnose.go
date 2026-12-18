package adapter

// OutboundDiagnostics is an outbound that tells more of itself than its errors do: an AmneziaWG
// endpoint, whose failed URL test says only that it timed out. Monitoring logs Diagnose when a
// test of it fails, and counts the WireBytes of each test. A lazy outbound answers for the real
// one, when it is loaded. //H
type OutboundDiagnostics interface {
	// Diagnose describes the outbound's state in one line, without keys or other secrets; "" when
	// there is nothing to say.
	Diagnose() string
	// WireBytes is what the outbound sent and received on the network, its own framing included;
	// false when it does not count them.
	WireBytes() (tx, rx uint64, ok bool)
}
