package main

import "golang.org/x/sys/windows"

func openBrowser(target string) error {
	url, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, url, nil, nil, windows.SW_SHOWNORMAL)
}
