// Package system is the operating system's keyring (Secret Service, macOS Keychain, Windows Credential Manager). It is
// apart from package keyring so that the Android core, which uses the Android Keystore, doesn't link it.
package system

// service names Beluga's entries. The account is a random ID per data directory, or its path (keyring.Remember), so
// several nodes on one machine keep separate keys.
const service = "beluga"
