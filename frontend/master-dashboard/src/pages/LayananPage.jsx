import React, { useCallback, useContext, useEffect, useState } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { Copy, Trash2 } from 'lucide-react';
import PageHeader from 'shared/ui/PageHeader';
import Button from 'shared/ui/Button';
import Badge from 'shared/ui/Badge';
import Alert from 'shared/ui/Alert';
import Modal from 'shared/ui/Modal';
import DataTable from 'shared/ui/DataTable';
import CustomDropdown from 'shared/ui/CustomDropdown';
import { money } from 'shared';
import { AuthContext } from '../context/AuthContext';
import { mediaSrc } from './BannerPromosiPage';
import { deleteLayanan, listLayanan } from '../api/layanan';
import { listBrandOptions } from '../api/brands';

const valueOf = (v) => (v?.target ? v.target.value : v);

// Katalog Layanan: produk selain paket umroh, per brand.
const LayananPage = () => {
  const navigate = useNavigate();
  const location = useLocation();
  const { isHolding } = useContext(AuthContext);
  const [searchParams, setSearchParams] = useSearchParams();
  const brandId = isHolding ? searchParams.get('brand') || '' : '';
  const [brands, setBrands] = useState([]);
  const [data, setData] = useState([]);
  const [loading, setLoading] = useState(true);
  const [errorMessage, setErrorMessage] = useState(null);
  const [successMessage, setSuccessMessage] = useState(null);
  const [hapus, setHapus] = useState(null);
  const [memproses, setMemproses] = useState(false);

  useEffect(() => {
    if (location.state?.successMessage) {
      setSuccessMessage(location.state.successMessage);
      window.history.replaceState({}, '');
    }
  }, [location.state]);

  useEffect(() => {
    if (isHolding) listBrandOptions().then((b) => setBrands(b || [])).catch(() => {});
  }, [isHolding]);

  const load = useCallback(async () => {
    setLoading(true);
    setErrorMessage(null);
    try {
      setData(await listLayanan(brandId));
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal memuat layanan.');
    } finally {
      setLoading(false);
    }
  }, [brandId]);

  useEffect(() => { load(); }, [load]);

  const salin = async (l) => {
    try {
      await navigator.clipboard.writeText(l.tautan);
      setErrorMessage(null);
      setSuccessMessage('Tautan disalin.');
    } catch {
      setErrorMessage('Tautan gagal disalin.');
    }
  };

  const konfirmasiHapus = async () => {
    setMemproses(true);
    try {
      await deleteLayanan(hapus.id);
      setHapus(null);
      setSuccessMessage('Layanan dihapus.');
      await load();
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal menghapus layanan.');
      setHapus(null);
    } finally {
      setMemproses(false);
    }
  };

  const keUbah = (l) => navigate(`/layanan/${l.id}/ubah`);
  const semuaBrand = isHolding && !brandId;

  const kolom = [
    { header: 'Layanan', key: 'nama', sortable: true },
    ...(semuaBrand ? [{ header: 'Brand', key: 'brand_nama', sortable: true }] : []),
    { header: 'Harga', key: 'harga', align: 'right', sortable: true },
    { header: 'Stok', key: 'stok', align: 'right' },
    { header: 'Status', key: 'status' },
    { header: 'Pesanan', key: 'jumlah_pesanan', align: 'right', sortable: true },
    { header: '', key: 'aksi', align: 'right' },
  ];

  const sel = (l, key) => {
    if (key === 'nama') {
      return (
        <div className="flex items-center gap-3">
          <img src={mediaSrc(`${l.gambar_url}?w=400`)} alt="" className="h-12 w-16 shrink-0 rounded-md border border-neutral-200 object-cover" />
          <button type="button" onClick={() => keUbah(l)} className="text-left font-medium text-neutral-900 hover:text-primary-600">
            {l.nama}
          </button>
        </div>
      );
    }
    if (key === 'harga') return <span className="whitespace-nowrap tabular-nums">{money(l.harga)}</span>;
    if (key === 'stok') {
      if (l.stok === 0) return <span className="font-medium text-danger-600">Habis</span>;
      return <span className="tabular-nums text-neutral-700">{l.stok === null ? '∞' : l.stok}</span>;
    }
    // Satu lencana per baris, istilah sama dengan menu Paket: Draft, Unlisted (tayang tanpa katalog, dibuka lewat tautan),
    // atau Published. Habis tampil di kolom Stok.
    if (key === 'status') {
      if (l.status !== 'tayang') return <Badge variant="warning">Draft</Badge>;
      return l.tampil_katalog ? <Badge variant="success">Published</Badge> : <Badge variant="neutral">Unlisted</Badge>;
    }
    if (key === 'jumlah_pesanan') return <span className="tabular-nums">{l.jumlah_pesanan}</span>;
    if (key === 'aksi') {
      return (
        <div className="flex items-center justify-end gap-1">
          {l.status === 'tayang' && l.tautan && (
            <Button size="sm" variant="ghost" aria-label="Salin tautan" title="Salin tautan" onClick={() => salin(l)}><Copy size={16} /></Button>
          )}
          {l.jumlah_pesanan === 0 && (
            <Button size="sm" variant="ghost" aria-label="Hapus layanan" title="Hapus" onClick={() => setHapus(l)}><Trash2 size={16} /></Button>
          )}
        </div>
      );
    }
    return l[key];
  };

  return (
    <div className="space-y-6">
      <PageHeader title="Layanan" actionLabel="+ Tambah Layanan" onAction={() => navigate(`/layanan/baru${brandId ? `?brand=${brandId}` : ''}`)} />
      {successMessage && <Alert variant="success" onClose={() => setSuccessMessage(null)}>{successMessage}</Alert>}
      {errorMessage && <Alert variant="error" onClose={() => setErrorMessage(null)}>{errorMessage}</Alert>}

      <DataTable
        columns={kolom}
        data={data}
        loading={loading}
        renderCell={sel}
        searchPlaceholder="Cari layanan"
        emptyMessage="Belum ada layanan."
        toolbarActions={isHolding && (
          <CustomDropdown
            value={brandId}
            onChange={(v) => setSearchParams(valueOf(v) ? { brand: valueOf(v) } : {}, { replace: true })}
            className="!mb-0 w-44"
            options={[{ value: '', label: 'Semua brand' }, ...brands.map((b) => ({ value: String(b.id), label: b.name }))]}
          />
        )}
      />

      <Modal
        isOpen={hapus !== null}
        onClose={() => !memproses && setHapus(null)}
        title="Hapus Layanan"
        size="sm"
        footer={(
          <>
            <Button variant="secondary" onClick={() => setHapus(null)} disabled={memproses}>Batal</Button>
            <Button variant="danger" isLoading={memproses} onClick={konfirmasiHapus}>Hapus</Button>
          </>
        )}
      >
        <p className="font-body text-sm text-neutral-700">Hapus {hapus?.nama}?</p>
      </Modal>
    </div>
  );
};

export default LayananPage;
