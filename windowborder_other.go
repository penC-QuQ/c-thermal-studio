//go:build !windows

package main

func removeWindowBorder(hwnd uintptr) {}
