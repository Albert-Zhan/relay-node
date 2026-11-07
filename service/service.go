// Package service defines the lifecycle shared by node controllers.
package service

// Service is started and closed by the panel manager.
type Service interface {
	Start() error
	Close() error
}
