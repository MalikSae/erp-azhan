import React, { useCallback, useEffect, useState } from 'react';
import { useLocation, useNavigate, useParams } from 'react-router-dom';
import PageHeader from 'shared/ui/PageHeader';
import Badge from 'shared/ui/Badge';
import Button from 'shared/ui/Button';
import Alert from 'shared/ui/Alert';
import Modal from 'shared/ui/Modal';
import Input from 'shared/ui/Input';
import Textarea from 'shared/ui/Textarea';
import FileInput from 'shared/ui/FileInput';
import SegmentedTabs from 'shared/ui/SegmentedTabs';
import LoadingSpinner from 'shared/ui/LoadingSpinner';
import { Surface, Section, Field } from 'shared/ui/DetailLayout';
import { money, openProtectedMedia } from 'shared';
import {
  STATUS_PESANAN, batalPesananLayanan, catatBayarPesananLayanan, getPesananLayanan, selesaikanPesananLayanan,
  ubahCatatanPesananLayanan, verifikasiPesananLayanan,
} from '../api/layanan';
import { uploadMedia } from '../api/media';

const waktu = (v) => (v ? new Intl.DateTimeFormat('id-ID', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(v)) : '-');
const TEKS_LINK = 'font-body text-sm font-medium text-neutral-900 underline decoration-neutral-300 underline-offset-2 hover:decoration-neutral-900';

const PesananLayananDetailPage = () => {
  const { id } = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const [p, setP] = useState(null);
  const [errorMessage, setErrorMessage] = useState(null);
  const [successMessage, setSuccessMessage] = useState(location.state?.successMessage || null);
  const [modal, setModal] = useState(null); // verifikasi | bayar | selesai | batal | catatan
  const [alasan, setAlasan] = useState('');
  const [tolak, setTolak] = useState(false);
  const [berkas, setBerkas] = useState({ url: '', nama: '' });
  const [hasilJenis, setHasilJenis] = useState('');
  const [tautan, setTautan] = useState('');
  const [catatan, setCatatan] = useState('');
  const [mengunggah, setMengunggah] = useState(false);
  const [memproses, setMemproses] = useState(false);
  const [galatModal, setGalatModal] = useState(null);

  useEffect(() => {
    if (location.state?.successMessage) window.history.replaceState({}, '');
  }, [location.state]);

  const load = useCallback(async () => {
    try {
      setP(await getPesananLayanan(id));
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal memuat pesanan.');
    }
  }, [id]);

  useEffect(() => { load(); }, [load]);

  const buka = (jenis) => {
    setModal(jenis);
    setAlasan('');
    setTolak(false);
    setBerkas({ url: '', nama: '' });
    setHasilJenis('');
    setTautan('');
    setCatatan(p?.catatan || '');
    setGalatModal(null);
  };

  const unggah = (kategori) => async (e) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setMengunggah(true);
    setGalatModal(null);
    try {
      setBerkas({ url: await uploadMedia(file, kategori), nama: file.name });
    } catch (err) {
      setGalatModal(err.response?.data?.error || 'Gagal mengunggah berkas.');
    } finally {
      setMengunggah(false);
    }
  };

  const jalankan = async (aksi, pesanSukses) => {
    setMemproses(true);
    setGalatModal(null);
    try {
      setP(await aksi());
      setModal(null);
      setSuccessMessage(pesanSukses);
      setErrorMessage(null);
    } catch (err) {
      setGalatModal(err.response?.data?.error || 'Permintaan gagal diproses. Coba lagi.');
    } finally {
      setMemproses(false);
    }
  };

  const lihat = (url, judul) => openProtectedMedia(url, judul).catch(() => setErrorMessage('Berkas belum dapat dibuka. Coba lagi.'));

  if (!p) {
    return (
      <div className="space-y-6">
        <PageHeader title="Detail Pesanan" onBack={() => navigate('/pesanan-layanan')} />
        {errorMessage ? <Alert variant="error">{errorMessage}</Alert> : <LoadingSpinner variant="card" />}
      </div>
    );
  }

  const status = STATUS_PESANAN[p.status];
  const menunggu = p.status === 'menunggu_pembayaran';
  const bisaBatal = menunggu || p.status === 'diproses';
  const bisaUbahCatatan = menunggu || p.status === 'diproses';

  let aksiUtama = null;
  if (menunggu && p.bukti_url) aksiUtama = <Button onClick={() => buka('verifikasi')}>Verifikasi</Button>;
  else if (menunggu) aksiUtama = <Button onClick={() => buka('bayar')}>Catat pembayaran</Button>;
  else if (p.status === 'diproses') aksiUtama = <Button onClick={() => buka('selesai')}>Selesaikan</Button>;

  const footer = (label, onClick, variant = 'primary', disabled = false) => (
    <>
      <Button variant="secondary" onClick={() => setModal(null)} disabled={memproses}>Batal</Button>
      <Button variant={variant} onClick={onClick} isLoading={memproses} disabled={disabled || mengunggah}>{label}</Button>
    </>
  );

  return (
    <div className="space-y-6">
      <PageHeader
        title={p.kode}
        onBack={() => navigate('/pesanan-layanan')}
        badges={<Badge variant={status?.variant}>{status?.label}</Badge>}
        meta={[p.nama_layanan, p.brand_nama, waktu(p.created_at)]}
      >
        {bisaBatal && <button type="button" onClick={() => buka('batal')} className={TEKS_LINK}>Batalkan</button>}
        {aksiUtama}
      </PageHeader>
      {successMessage && <Alert variant="success" onClose={() => setSuccessMessage(null)}>{successMessage}</Alert>}
      {errorMessage && <Alert variant="error" onClose={() => setErrorMessage(null)}>{errorMessage}</Alert>}

      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-3">
        <Surface className="divide-y divide-neutral-200 lg:col-span-2">
          <Section title="Pesanan">
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Field label="Layanan">{p.nama_layanan}</Field>
              <Field label="Harga">{money(p.harga)}</Field>
              <Field label="Jumlah">{p.jumlah}</Field>
              <Field label="Total"><span className="tabular-nums">{money(p.total)}</span></Field>
            </div>
          </Section>
          <Section
            title={p.instruksi_catatan || 'Catatan'}
            aside={bisaUbahCatatan && <button type="button" onClick={() => buka('catatan')} className={TEKS_LINK}>Ubah</button>}
          >
            <p className="whitespace-pre-line font-body text-sm text-neutral-800">{p.catatan || '-'}</p>
          </Section>
          <Section title="Pembayaran">
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Field label="Bukti transfer">
                {p.bukti_url ? <button type="button" onClick={() => lihat(p.bukti_url, 'Bukti Transfer')} className={TEKS_LINK}>Lihat bukti</button> : 'Belum ada'}
              </Field>
              {p.bukti_at && <Field label="Bukti dikirim">{waktu(p.bukti_at)}</Field>}
              {menunggu && p.batas_bayar && <Field label="Batas bayar">{waktu(p.batas_bayar)}</Field>}
              {p.bukti_ditolak_alasan && <Field label="Bukti ditolak">{p.bukti_ditolak_alasan}</Field>}
              {p.diproses_at && <Field label="Diterima">{waktu(p.diproses_at)}{p.diverifikasi_oleh ? ` · ${p.diverifikasi_oleh}` : ''}</Field>}
            </div>
          </Section>
          {p.status === 'selesai' && (
            <Section title="Hasil">
              {!p.hasil_url ? (
                <p className="font-body text-sm text-neutral-500">Tanpa lampiran.</p>
              ) : p.hasil_jenis === 'file' ? (
                <button type="button" onClick={() => lihat(p.hasil_url, 'Hasil Pesanan')} className={TEKS_LINK}>Lihat berkas</button>
              ) : (
                <a href={p.hasil_url} target="_blank" rel="noreferrer" className={`${TEKS_LINK} break-all`}>{p.hasil_url}</a>
              )}
            </Section>
          )}
          {p.status === 'batal' && (
            <Section title="Pembatalan">
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <Field label="Dibatalkan">{waktu(p.batal_at)}{p.dibatalkan_oleh ? ` · ${p.dibatalkan_oleh}` : ''}</Field>
                <Field label="Alasan">{p.batal_alasan || 'Dibatalkan pembeli'}</Field>
              </div>
            </Section>
          )}
        </Surface>

        <Surface className="divide-y divide-neutral-200">
          <Section title="Pembeli">
            <div className="space-y-4">
              <Field label="Nama">{p.akun_nama}</Field>
              {p.akun_no_hp && <Field label="WhatsApp">{p.akun_no_hp}</Field>}
            </div>
          </Section>
          {p.komisi_per_unit > 0 && (
            <Section title="Komisi Agen">
              <div className="space-y-4">
                <Field label="Agen">{p.komisi_akun_nama || (p.diproses_at ? 'Tanpa agen' : '-')}</Field>
                <Field label="Nominal">{p.komisi_nominal ? money(p.komisi_nominal) : money(p.komisi_per_unit * p.jumlah)}</Field>
              </div>
            </Section>
          )}
          <Section title="Riwayat">
            <div className="space-y-4">
              <Field label="Dibuat">{waktu(p.created_at)}{p.dicatat_oleh ? ` · ${p.dicatat_oleh}` : ''}</Field>
              {p.selesai_at && <Field label="Selesai">{waktu(p.selesai_at)}</Field>}
            </div>
          </Section>
        </Surface>
      </div>

      <Modal
        isOpen={modal === 'verifikasi'}
        onClose={() => !memproses && setModal(null)}
        title="Verifikasi Pembayaran"
        size="sm"
        footer={tolak
          ? footer('Tolak bukti', () => jalankan(() => verifikasiPesananLayanan(id, false, alasan), 'Bukti ditolak.'), 'danger', !alasan.trim())
          : footer('Terima', () => jalankan(() => verifikasiPesananLayanan(id, true, ''), 'Pembayaran diterima.'))}
      >
        <div className="space-y-4">
          {galatModal && <Alert variant="error">{galatModal}</Alert>}
          <div className="flex items-center justify-between gap-3 rounded-xl border border-neutral-200 bg-neutral-50 px-4 py-3 font-body text-sm">
            <span className="text-neutral-600">Total</span>
            <span className="font-medium tabular-nums text-neutral-900">{money(p.total)}</span>
          </div>
          <button type="button" onClick={() => lihat(p.bukti_url, 'Bukti Transfer')} className={TEKS_LINK}>Lihat bukti</button>
          <SegmentedTabs tabs={[{ id: 'terima', label: 'Terima' }, { id: 'tolak', label: 'Tolak' }]} value={tolak ? 'tolak' : 'terima'} onChange={(v) => setTolak(v === 'tolak')} />
          {tolak && <Input label="Alasan" name="alasan" required maxLength={255} value={alasan} onChange={(e) => setAlasan(e.target.value)} placeholder="Nominal tidak sesuai" className="!mb-0" />}
        </div>
      </Modal>

      <Modal
        isOpen={modal === 'bayar'}
        onClose={() => !memproses && setModal(null)}
        title="Catat Pembayaran"
        size="sm"
        footer={footer('Simpan', () => jalankan(() => catatBayarPesananLayanan(id, berkas.url), 'Pembayaran dicatat.'))}
      >
        <div className="space-y-4">
          {galatModal && <Alert variant="error">{galatModal}</Alert>}
          <div className="flex items-center justify-between gap-3 rounded-xl border border-neutral-200 bg-neutral-50 px-4 py-3 font-body text-sm">
            <span className="text-neutral-600">Total</span>
            <span className="font-medium tabular-nums text-neutral-900">{money(p.total)}</span>
          </div>
          <FileInput
            label="Bukti transfer"
            accept="image/jpeg,image/png,image/webp,application/pdf"
            value={berkas.nama}
            onChange={unggah('payment-proofs')}
            onRemove={() => setBerkas({ url: '', nama: '' })}
            isUploading={mengunggah}
            uploadingText="Mengunggah bukti..."
            placeholder="Pilih berkas..."
          />
        </div>
      </Modal>

      <Modal
        isOpen={modal === 'selesai'}
        onClose={() => !memproses && setModal(null)}
        title="Selesaikan Pesanan"
        size="sm"
        footer={footer('Selesaikan', () => jalankan(
          () => selesaikanPesananLayanan(id, hasilJenis, hasilJenis === 'file' ? berkas.url : hasilJenis === 'tautan' ? tautan : ''),
          'Pesanan selesai.',
        ), 'primary', (hasilJenis === 'file' && !berkas.url) || (hasilJenis === 'tautan' && !tautan.trim()))}
      >
        <div className="space-y-4">
          {galatModal && <Alert variant="error">{galatModal}</Alert>}
          <SegmentedTabs
            tabs={[{ id: '', label: 'Tanpa lampiran' }, { id: 'file', label: 'Berkas' }, { id: 'tautan', label: 'Tautan' }]}
            value={hasilJenis}
            onChange={setHasilJenis}
          />
          {hasilJenis === 'file' && (
            <FileInput
              label="Berkas hasil"
              accept="image/jpeg,image/png,image/webp,application/pdf"
              value={berkas.nama}
              onChange={unggah('layanan-hasil')}
              onRemove={() => setBerkas({ url: '', nama: '' })}
              isUploading={mengunggah}
              uploadingText="Mengunggah berkas..."
              placeholder="Pilih berkas..."
            />
          )}
          {hasilJenis === 'tautan' && <Input label="Tautan" name="tautan" required value={tautan} onChange={(e) => setTautan(e.target.value)} placeholder="https://" className="!mb-0" />}
        </div>
      </Modal>

      <Modal
        isOpen={modal === 'batal'}
        onClose={() => !memproses && setModal(null)}
        title="Batalkan Pesanan"
        size="sm"
        footer={footer('Batalkan pesanan', () => jalankan(() => batalPesananLayanan(id, alasan), 'Pesanan dibatalkan.'), 'danger', !alasan.trim())}
      >
        <div className="space-y-4">
          {galatModal && <Alert variant="error">{galatModal}</Alert>}
          <p className="font-body text-sm text-neutral-700">
            Batalkan {p.kode}?{p.status === 'diproses' ? ` Kembalikan ${money(p.total)} ke pembeli secara manual.` : ''}
          </p>
          <Input label="Alasan" name="alasan_batal" required maxLength={255} value={alasan} onChange={(e) => setAlasan(e.target.value)} placeholder="Jadwal penuh" className="!mb-0" />
        </div>
      </Modal>

      <Modal
        isOpen={modal === 'catatan'}
        onClose={() => !memproses && setModal(null)}
        title="Ubah Catatan"
        size="sm"
        footer={footer('Simpan', () => jalankan(() => ubahCatatanPesananLayanan(id, catatan), 'Perubahan disimpan.'))}
      >
        <div className="space-y-4">
          {galatModal && <Alert variant="error">{galatModal}</Alert>}
          <Textarea label={p.instruksi_catatan || 'Catatan'} name="catatan" rows={4} maxLength={2000} value={catatan} onChange={(e) => setCatatan(e.target.value)} />
        </div>
      </Modal>
    </div>
  );
};

export default PesananLayananDetailPage;
