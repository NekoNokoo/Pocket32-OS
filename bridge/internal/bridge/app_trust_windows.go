package bridge

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	trustDLL       = windows.NewLazySystemDLL("wintrust.dll")
	providerData   = trustDLL.NewProc("WTHelperProvDataFromStateData")
	providerSigner = trustDLL.NewProc("WTHelperGetProvSignerFromChain")
	providerCert   = trustDLL.NewProc("WTHelperGetProvCertFromChain")
)

// Pin the verified leaf's public key, never a display name or an unverified
// certificate from the PE resources. The caller holds a deny-write file handle.
func verifiedAppSigner(file *os.File) string {
	path, err := windows.UTF16PtrFromString(file.Name())
	if err != nil || providerData.Find() != nil || providerSigner.Find() != nil || providerCert.Find() != nil {
		return ""
	}
	info := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: path, File: windows.Handle(file.Fd())}
	data := windows.WinTrustData{
		Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE,
		UnionChoice: windows.WTD_CHOICE_FILE, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info),
		StateAction: windows.WTD_STATEACTION_VERIFY, ProvFlags: windows.WTD_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT,
	}
	verifyErr := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	}()
	if verifyErr != nil || data.StateData == 0 {
		return ""
	}
	provider, _, _ := providerData.Call(uintptr(data.StateData))
	if provider == 0 {
		return ""
	}
	signer, _, _ := providerSigner.Call(provider, 0, 0, 0)
	if signer == 0 {
		return ""
	}
	addr, _, _ := providerCert.Call(signer, 0)
	if addr == 0 {
		return ""
	}
	// Copy only the documented CRYPT_PROVIDER_CERT prefix while WinTrust owns it.
	var prefix struct {
		Size uint32
		Cert *windows.CertContext
	}
	if windows.ReadProcessMemory(windows.CurrentProcess(), addr, (*byte)(unsafe.Pointer(&prefix)), unsafe.Sizeof(prefix), nil) != nil || uintptr(prefix.Size) < unsafe.Sizeof(prefix) {
		return ""
	}
	cert := prefix.Cert
	if cert == nil || cert.EncodedCert == nil || cert.Length == 0 || cert.Length > 1<<20 {
		return ""
	}
	leaf, err := x509.ParseCertificate(unsafe.Slice(cert.EncodedCert, cert.Length))
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(hash[:])
}
