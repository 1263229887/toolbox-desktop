//go:build !darwin || !cgo

package main

import "net/http"

var xSystemProxy = http.ProxyFromEnvironment
