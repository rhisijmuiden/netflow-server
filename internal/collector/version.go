package collector

import (
	"github.com/netsampler/goflow2/v2/decoders/netflow"
	"github.com/netsampler/goflow2/v2/decoders/netflowlegacy"
)

func versionOf(msg interface{}) uint16 {
	switch msg.(type) {
	case *netflowlegacy.PacketNetFlowV5:
		return 5
	case *netflow.NFv9Packet:
		return 9
	case *netflow.IPFIXPacket:
		return 10
	}
	return 0
}
