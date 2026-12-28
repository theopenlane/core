package models

import "io"

// PortProtocol is a port and protocol a system uses
type PortProtocol struct {
	// ServiceName is the name of the service using the port
	ServiceName string `json:"serviceName,omitempty"`
	// Port is the port number or range
	Port string `json:"port,omitempty"`
	// TransportProtocol is the transport protocol used on the port
	TransportProtocol string `json:"transportProtocol,omitempty"`
	// Encryption is how traffic on the port is encrypted
	Encryption string `json:"encryption,omitempty"`
	// Purpose is what the port is used for
	Purpose string `json:"purpose,omitempty"`
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (p PortProtocol) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, p)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (p *PortProtocol) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, p)
}
