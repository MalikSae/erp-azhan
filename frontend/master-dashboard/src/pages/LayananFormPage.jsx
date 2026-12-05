import React, { useContext, useEffect, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import PageHeader from 'shared/ui/PageHeader';
import FormLayout, { FormSection, FormAside, SidebarSection } from 'shared/ui/FormLayout';
import Input from 'shared/ui/Input';
import Textarea from 'shared/ui/Textarea';
import CurrencyInput from 'shared/ui/CurrencyInput';
import CustomDropdown from 'shared/ui/CustomDropdown';
import FileInput from 'shared/ui/FileInput';
import Toggle from 'shared/ui/Toggle';
import Checkbox from 'shared/ui/Checkbox';
import Button from 'shared/ui/Button';
import Alert from 'shared/ui/Alert';
import LoadingSpinner from 'shared/ui/LoadingSpinner';
import { AuthContext } from '../context/AuthContext';
import { mediaSrc } from './BannerPromosiPage';
import { createLayanan, getLayanan, updateLayanan } from '../api/layanan';
import { listBrandOptions } from '../api/brands';
import { uploadMedia } from '../api/media';
import PotongGambarModal from '../components/PotongGambarModal';
import { UKURAN_LAYANAN, bacaGambar, cukupBesarUntuk, lepasGambar, pasRasio, siapkanGambarPas } from '../utils/gambarBanner';

const KOSONG = {
  nama: '', slug: '', gambar_url: '', deskripsi: '', harga: '', stok: '', instruksi_catatan: '', catatan_wajib: false,
  komisi_agen: '', status: 'draf', tampil_katalog: true,
};
const valueOf = (v) => (v?.target ? v.target.value : v);
const angka = (v) => (v === '' || v === null || v === undefined ? null : Number(v));

const LayananFormPage = () => {
  const { id } = useParams();
  const isEdit = Boolean(id);
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const { isHolding } = useContext(AuthContext);
  const [brandId, setBrandId] = useState(isHolding ? searchParams.get('brand') || '' : '');
  const [brands, setBrands] = useState([]);
  const [form, setForm] = useState(KOSONG);
  const [pratinjau, setPratinjau] = useState(null);
  const [mengunggah, setMengunggah] = useState(false);
  const [potong, setPotong] = useState(null);
  const [isLoading, setIsLoading] = useState(isEdit);
  const [isSaving, setIsSaving] = useState(false);
  const [errorMessage, setErrorMessage] = useState(null);
  const kembali = () => navigate('/layanan');

  useEffect(() => {
    if (isHolding && !isEdit) listBrandOptions().then((b) => setBrands(b || [])).catch(() => {});
  }, [isHolding, isEdit]);

  useEffect(() => {
    if (!isEdit) return undefined;
    let batal = false;
    getLayanan(id)
      .then((l) => {
        if (batal) return;
        setForm({
          nama: l.nama, slug: l.slug, gambar_url: l.gambar_url, deskripsi: l.deskripsi, harga: l.harga,
          stok: l.stok ?? '', instruksi_catatan: l.instruksi_catatan || '', catatan_wajib: l.catatan_wajib,
          komisi_agen: l.komisi_agen ?? '', status: l.status, tampil_katalog: l.tampil_katalog, brand_nama: l.brand_nama,
        });
        setPratinjau(mediaSrc(l.gambar_url));
      })
      .catch((err) => !batal && setErrorMessage(err.response?.data?.error || 'Gagal memuat layanan.'))
      .finally(() => !batal && setIsLoading(false));
    return () => { batal = true; };
  }, [id, isEdit]);

  const unggah = async (berkas) => {
    setPratinjau(URL.createObjectURL(berkas));
    setMengunggah(true);
    try {
      const url = await uploadMedia(berkas, 'layanan');
      setForm((f) => ({ ...f, gambar_url: url }));
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal mengunggah gambar.');
      setPratinjau(null);
    } finally {
      setMengunggah(false);
    }
  };

  // Gambar 4:3 langsung diunggah (dikecilkan bila perlu); rasio lain dipotong dulu.
  const pilihGambar = async (e) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setErrorMessage(null);
    let img;
    try {
      img = await bacaGambar(file);
      if (!cukupBesarUntuk(img, UKURAN_LAYANAN)) throw new Error('Gambar minimal 1200 × 900 px');
      if (pasRasio(img, UKURAN_LAYANAN)) {
        const siap = await siapkanGambarPas(file, img, UKURAN_LAYANAN);
        lepasGambar(img);
        await unggah(siap);
      } else setPotong({ img, file });
    } catch (err) {
      lepasGambar(img);
      setErrorMessage(err.message);
    }
  };

  const simpan = async () => {
    setIsSaving(true);
    setErrorMessage(null);
    const payload = {
      nama: form.nama, slug: form.slug, gambar_url: form.gambar_url, deskripsi: form.deskripsi,
      harga: angka(form.harga) || 0, stok: angka(form.stok), komisi_agen: angka(form.komisi_agen),
      instruksi_catatan: form.instruksi_catatan, catatan_wajib: form.catatan_wajib,
      status: form.status, tampil_katalog: form.tampil_katalog,
      brand_id: brandId ? Number(brandId) : undefined,
    };
    try {
      if (isEdit) await updateLayanan(id, payload);
      else await createLayanan(payload);
      navigate('/layanan', { state: { successMessage: isEdit ? 'Perubahan disimpan.' : 'Layanan ditambahkan.' } });
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal menyimpan layanan.');
      setIsSaving(false);
    }
  };

  const ubah = (key) => (e) => setForm((f) => ({ ...f, [key]: valueOf(e) }));
  const judul = isEdit ? 'Ubah Layanan' : 'Tambah Layanan';
  const perluBrand = isHolding && !isEdit && !brandId;
  const bisaSimpan = !mengunggah && !perluBrand && form.gambar_url && form.nama.trim() && form.deskripsi.trim() && Number(form.harga) > 0;

  if (isLoading) {
    return (
      <div className="space-y-6">
        <PageHeader title={judul} onBack={kembali} />
        <LoadingSpinner variant="card" />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <PageHeader title={judul} onBack={kembali} />
      {errorMessage && <Alert variant="error" onClose={() => setErrorMessage(null)}>{errorMessage}</Alert>}
      <FormLayout>
        <FormSection title="Layanan">
          <div className="space-y-4">
            <Input label="Nama layanan" name="nama" required maxLength={150} value={form.nama} onChange={ubah('nama')} placeholder="Badal Umroh" className="!mb-0" />
            <FileInput
              label="Gambar"
              required
              accept="image/jpeg,image/png,image/webp"
              value={form.gambar_url}
              previewUrl={pratinjau}
              onChange={pilihGambar}
              onRemove={() => { setPratinjau(null); setForm((f) => ({ ...f, gambar_url: '' })); }}
              isUploading={mengunggah}
              uploadingText="Mengunggah gambar..."
              helperText="1200 × 900 px (rasio 4:3), JPG/PNG/WebP"
              placeholder="Pilih gambar..."
            />
            <Textarea label="Deskripsi" name="deskripsi" required rows={6} maxLength={5000} value={form.deskripsi} onChange={ubah('deskripsi')} />
          </div>
        </FormSection>
        <FormSection title="Harga dan Stok">
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <CurrencyInput label="Harga" name="harga" required value={form.harga} onChange={ubah('harga')} className="!mb-0" />
            <Input label="Stok" name="stok" type="number" min={0} value={form.stok} onChange={ubah('stok')} placeholder="Tanpa batas" className="!mb-0" />
            <CurrencyInput label="Komisi agen" name="komisi_agen" value={form.komisi_agen} onChange={ubah('komisi_agen')} placeholder="Tanpa komisi" className="!mb-0" />
          </div>
        </FormSection>
        <FormSection title="Catatan Pembeli">
          <div className="space-y-4">
            <Input label="Instruksi catatan" name="instruksi_catatan" maxLength={255} value={form.instruksi_catatan} onChange={ubah('instruksi_catatan')} placeholder="Nama yang dibadalkan dan tanggal wafat" className="!mb-0" />
            {form.instruksi_catatan.trim() && (
              <Checkbox id="catatan_wajib" label="Catatan wajib" checked={form.catatan_wajib} onChange={(v) => setForm((f) => ({ ...f, catatan_wajib: v }))} />
            )}
          </div>
        </FormSection>
        <FormAside>
          {isHolding && !isEdit && (
            <SidebarSection title="Brand">
              <CustomDropdown
                value={brandId}
                onChange={(v) => setBrandId(valueOf(v))}
                className="!mb-0"
                options={[{ value: '', label: 'Pilih brand' }, ...brands.map((b) => ({ value: String(b.id), label: b.name }))]}
              />
            </SidebarSection>
          )}
          {isEdit && form.brand_nama && (
            <SidebarSection title="Brand">
              <p className="font-body text-sm text-neutral-800">{form.brand_nama}</p>
            </SidebarSection>
          )}
          <SidebarSection title="Status">
            <div className="space-y-4">
              <label htmlFor="layanan_tayang" className="flex items-center justify-between gap-3 font-body text-sm text-neutral-800">
                Tayang
                <Toggle id="layanan_tayang" name="status" checked={form.status === 'tayang'} onChange={(e) => setForm((f) => ({ ...f, status: e.target.checked ? 'tayang' : 'draf' }))} />
              </label>
              <label htmlFor="layanan_katalog" className="flex items-center justify-between gap-3 font-body text-sm text-neutral-800">
                Tampil di katalog
                <Toggle id="layanan_katalog" name="tampil_katalog" checked={form.tampil_katalog} onChange={(e) => setForm((f) => ({ ...f, tampil_katalog: e.target.checked }))} />
              </label>
            </div>
          </SidebarSection>
          {isEdit && (
            <SidebarSection title="Slug">
              <Input name="slug" maxLength={160} value={form.slug} onChange={ubah('slug')} className="!mb-0" aria-label="Slug" />
            </SidebarSection>
          )}
          <SidebarSection>
            <Button className="w-full" onClick={simpan} isLoading={isSaving} disabled={!bisaSimpan}>Simpan</Button>
          </SidebarSection>
        </FormAside>
      </FormLayout>
      {potong && (
        <PotongGambarModal
          img={potong.img}
          file={potong.file}
          ukuran={UKURAN_LAYANAN}
          onBatal={() => {
            lepasGambar(potong.img);
            setPotong(null);
          }}
          onSelesai={(hasil) => {
            lepasGambar(potong.img);
            setPotong(null);
            unggah(hasil);
          }}
        />
      )}
    </div>
  );
};

export default LayananFormPage;
