package main

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
)

const maxPanelIPs = 16

func normalizePanelIPs(input []netip.Addr) ([]netip.Addr, error) {
	if len(input) == 0 || len(input) > maxPanelIPs {
		return nil, errors.New("provide 1 to 16 panel IP addresses")
	}
	ips := make([]netip.Addr, 0, len(input))
	for _, ip := range input {
		ip = ip.Unmap()
		if ip.Zone() != "" || !(ip.IsGlobalUnicast() || ip.IsLoopback()) {
			return nil, errors.New("panel IP must be an IPv4 or IPv6 unicast address without a zone")
		}
		ips = append(ips, ip)
	}
	slices.SortFunc(ips, netip.Addr.Compare)
	return slices.Compact(ips), nil
}

func encodePanelIPs(input []netip.Addr) (string, error) {
	ips, err := normalizePanelIPs(input)
	if err != nil {
		return "", err
	}
	return joinPanelIPs(ips, ","), nil
}

func joinPanelIPs(ips []netip.Addr, separator string) string {
	values := make([]string, 0, len(ips))
	for _, ip := range ips {
		values = append(values, ip.String())
	}
	return strings.Join(values, separator)
}

func matchPanelIPs(bound string, requested []netip.Addr) bool {
	allowed := strings.Split(bound, ",")
	for _, ip := range requested {
		if !slices.Contains(allowed, ip.String()) {
			return false
		}
	}
	return len(requested) > 0
}
