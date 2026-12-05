import React, { useContext, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import PageHeader from 'shared/ui/PageHeader';
import FormLayout, { FormSection, FormAside, SidebarSection } from 'shared/ui/FormLayout';
import Input from 'shared/ui/Input';
import Textarea from 'shared/ui/Textarea';
import CustomDropdown from 'shared/ui/CustomDropdown';
import FileInput from 'shared/ui/FileInput';
import Toggle from 'shared/ui/Toggle';
import Button from 'shared/ui/Button';
import Alert from 'shared/ui/Alert';
import { money } from 'shared';
import { AuthContext } from '../context/AuthContext';
import { bisaDipesan, cariAkunPembeli, createPesananLayanan, listLayanan } from '../api/layanan';
import { TEKS_LINK } from './PesananLayananDetailPage';
import { listBrandOptions } from '../api/brands';
import { uploadMedia } from '../api/media';

const valueOf = (v) => (v?.target ? v.target.value : v);

// Catat pesanan layanan untuk akun pembeli (mis. pesanan lewat WA).
const PesananLayananFormPage = () => {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const { isHolding } = useContext(AuthContext);
  const [brandId, setBrandId] = useState(isHolding ? searchParams.get('brand') || '' : '');
  const [brands, setBrands] = useState([]);
  const [layanan, setLayanan] = useState([]);
  const [cari, setCari] = useState('');
  const [hasilCari, setHasilCari] = useState([]);
  const [akun, setAkun] = useState(null);
  const [layananId, setLayananId] = useState('');
  const [jumlah, setJumlah] = useState(1);
  const [catatan, setCatatan] = useState('');
  const [dibayar, setDibayar] = useState(false);
  const [bukti, setBukti] = useState('');
  const [namaBukti, setNamaBukti] = useState('');
  const [mengunggah, setMengunggah] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [errorMessage, setErrorMessage] = useState(null);
  const kembali = () => navigate('/pesanan-layanan');
  const perluBrand = isHolding && !brandId;

  useEffect(() => {
    if (isHolding) listBrandOptions().then((b) => setBrands(b || [])).catch(() => {});
  }, [isHolding]);

  useEffect(() => {
    setAkun(null);
    setLayananId('');
    if (perluBrand) {
      setLayanan([]);
      return;
    }
    listLayanan(brandId).then(setLayanan).catch(() => setLayanan([]));
  }, [brandId, perluBrand]);

  useEffect(() => {
    if (perluBrand || akun || cari.trim().length < 2) {
      setHasilCari([]);
      return undefined;
    }
    const t = setTimeout(() => {
      cariAkunPembeli(brandId, cari.trim()).then(setHasilCari).catch(() => setHasilCari([]));
    }, 250);
    return () => clearTimeout(t);
  }, [cari, brandId, perluBrand, akun]);

  const pilihan = useMemo(() => layanan.find((l) => String(l.id) === String(layananId)), [layanan, layananId]);
  const total = pilihan ? pilihan.harga * (Number(jumlah) || 0) : 0;

  const unggahBukti = async (e) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setMengunggah(true);
    setErrorMessage(null);
    try {
      setBukti(await uploadMedia(file, 'payment-proofs'));
      setNamaBukti(file.name);
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal mengunggah bukti.');
    } finally {
      setMengunggah(false);
    }
  };

  const simpan = async () => {
    setIsSaving(true);
    setErrorMessage(null);
    try {
      const p = await createPesananLayanan({
        akun_id: akun.id, layanan_id: Number(layananId), jumlah: Number(jumlah), catatan,
        dibayar, bukti_url: dibayar && bukti ? bukti : null,
      });
      navigate(`/pesanan-layanan/${p.id}`, { state: { successMessage: 'Pesanan dicatat.' } });
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal mencatat pesanan.');
      setIsSaving(false);
    }
  };

  const bisaSimpan = akun && pilihan && Number(jumlah) >= 1 && !mengunggah && (!pilihan.catatan_wajib || catatan.trim());

  return (
    <div className="space-y-6">
      <PageHeader title="Catat Pesanan" onBack={kembali} />
      {errorMessage && <Alert variant="error" onClose={() => setErrorMessage(null)}>{errorMessage}</Alert>}
      <FormLayout>
        <FormSection title="Pembeli">
          {akun ? (
            <div className="flex items-center justify-between gap-3 rounded-xl border border-neutral-200 bg-neutral-50 px-4 py-3">
              <div className="min-w-0">
                <p className="font-body text-sm font-medium text-neutral-900">{akun.nama}</p>
                {akun.no_hp && <p className="font-body text-xs text-neutral-500">{akun.no_hp}</p>}
              </div>
              <button type="button" onClick={() => { setAkun(null); setCari(''); }} className={TEKS_LINK}>
                Ganti
              </button>
            </div>
          ) : (
            <div className="space-y-2">
              <Input label="Akun pembeli" name="cari_akun" required value={cari} onChange={(e) => setCari(e.target.value)} placeholder="Nama, WA, atau email" disabled={perluBrand} className="!mb-0" />
              {hasilCari.length > 0 && (
                <div className="divide-y divide-neutral-200 overflow-hidden rounded-xl border border-neutral-200">
                  {hasilCari.map((a) => (
                    <button key={a.id} type="button" onClick={() => setAkun(a)} className="flex w-full items-center justify-between gap-3 px-4 py-2.5 text-left hover:bg-neutral-50">
                      <span className="font-body text-sm text-neutral-900">{a.nama}</span>
                      <span className="font-body text-xs text-neutral-500">{a.no_hp}</span>
                    </button>
                  ))}
                </div>
              )}
              {cari.trim().length >= 2 && hasilCari.length === 0 && <p className="font-body text-xs text-neutral-500">Tidak ditemukan.</p>}
            </div>
          )}
        </FormSection>
        <FormSection title="Layanan">
          <div className="space-y-4">
            <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
              <CustomDropdown
                label="Layanan"
                required
                value={layananId}
                onChange={(v) => setLayananId(valueOf(v))}
                className="!mb-0"
                options={[
                  { value: '', label: 'Pilih layanan' },
                  ...layanan.filter(bisaDipesan).map((l) => ({ value: String(l.id), label: l.nama })),
                ]}
              />
              <Input label="Jumlah" name="jumlah" type="number" min={1} max={pilihan?.stok ?? undefined} required value={jumlah} onChange={(e) => setJumlah(e.target.value)} className="!mb-0" />
            </div>
            {pilihan?.instruksi_catatan && (
              <Textarea label={pilihan.instruksi_catatan} name="catatan" required={pilihan.catatan_wajib} rows={3} maxLength={2000} value={catatan} onChange={(e) => setCatatan(e.target.value)} />
            )}
          </div>
        </FormSection>
        <FormSection title="Pembayaran">
          <div className="space-y-4">
            <label htmlFor="sudah_dibayar" className="flex items-center justify-between gap-3 font-body text-sm text-neutral-800">
              Sudah dibayar
              <Toggle id="sudah_dibayar" name="dibayar" checked={dibayar} onChange={(e) => setDibayar(e.target.checked)} />
            </label>
            {dibayar && (
              <>
                <Input label="Nominal" name="nominal" value={money(total)} readOnly className="!mb-0" />
                <FileInput
                  label="Bukti transfer"
                  accept="image/jpeg,image/png,image/webp,application/pdf"
                  value={namaBukti}
                  onChange={unggahBukti}
                  onRemove={() => { setBukti(''); setNamaBukti(''); }}
                  isUploading={mengunggah}
                  uploadingText="Mengunggah bukti..."
                  placeholder="Pilih berkas..."
                />
              </>
            )}
          </div>
        </FormSection>
        <FormAside>
          {isHolding && (
            <SidebarSection title="Brand">
              <CustomDropdown
                value={brandId}
                onChange={(v) => setBrandId(valueOf(v))}
                className="!mb-0"
                options={[{ value: '', label: 'Pilih brand' }, ...brands.map((b) => ({ value: String(b.id), label: b.name }))]}
              />
            </SidebarSection>
          )}
          <SidebarSection title="Ringkasan">
            <div className="space-y-2 font-body text-sm">
              <div className="flex justify-between gap-3 text-neutral-600">
                <span>Harga</span>
                <span className="tabular-nums">{pilihan ? money(pilihan.harga) : '-'}</span>
              </div>
              <div className="flex justify-between gap-3 text-neutral-600">
                <span>Jumlah</span>
                <span className="tabular-nums">{Number(jumlah) || 0}</span>
              </div>
              <div className="flex justify-between gap-3 border-t border-neutral-200 pt-2 font-medium text-neutral-900">
                <span>Total</span>
                <span className="tabular-nums">{money(total)}</span>
              </div>
            </div>
          </SidebarSection>
          <SidebarSection>
            <Button className="w-full" onClick={simpan} isLoading={isSaving} disabled={!bisaSimpan}>Simpan</Button>
          </SidebarSection>
        </FormAside>
      </FormLayout>
    </div>
  );
};

export default PesananLayananFormPage;
