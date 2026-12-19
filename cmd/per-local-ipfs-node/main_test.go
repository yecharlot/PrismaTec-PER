package main

import "testing"

func TestValidateAdminListenAddressRequiresLoopback(t *testing.T) {
	tests := []struct {
		address string
		wantErr bool
	}{
		{address: "127.0.0.1:8788"},
		{address: "localhost:8788"},
		{address: "[::1]:8788"},
		{address: "0.0.0.0:8788", wantErr: true},
		{address: ":8788", wantErr: true},
		{address: "192.0.2.10:8788", wantErr: true},
		{address: "not-an-address", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.address, func(t *testing.T) {
			err := validateAdminListenAddress(test.address)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateAdminListenAddress(%q) error=%v, wantErr=%v", test.address, err, test.wantErr)
			}
		})
	}
}
