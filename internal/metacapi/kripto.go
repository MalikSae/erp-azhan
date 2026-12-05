package metacapi

import "erp-azhan/api/internal/shared"

// Token CAPI disimpan terenkripsi lewat shared.EnkripsiRahasia (AES-256-GCM, kunci turunan JWT_SECRET).
// Label info tidak boleh diubah: token yang sudah tersimpan diturunkan dengan label ini.
const infoKunci = "erp-azhan meta-capi token v1"

var errKunciTidakAda = shared.ErrKunciServerTidakAda

func kunciTersedia() bool { return shared.KunciServerTersedia() }

func enkripsi(teks string) ([]byte, error) { return shared.EnkripsiRahasia(infoKunci, teks) }

func dekripsi(data []byte) (string, error) { return shared.DekripsiRahasia(infoKunci, data) }
