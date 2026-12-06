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
import { AuthContext } from '../context/AuthContext';
import { deleteLandingPage, labelKategori, listLandingPage } from '../api/landingPage';
import { listBrandOptions } from '../api/brands';

const valueOf = (v) => (v?.target ? v.target.value : v);

// Landing Page per brand: gambar bersusun dan satu tombol, tampil di web publik /landing/{slug}.
const LandingPagePage = () => {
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
      setData(await listLandingPage(brandId));
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal memuat landing page.');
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
      await deleteLandingPage(hapus.id);
      setHapus(null);
      setSuccessMessage('Landing page dihapus.');
      await load();
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal menghapus landing page.');
      setHapus(null);
    } finally {
      setMemproses(false);
    }
  };

  const semuaBrand = isHolding && !brandId;

  const kolom = [
    { header: 'Landing page', key: 'nama', sortable: true },
    ...(semuaBrand ? [{ header: 'Brand', key: 'brand_nama', sortable: true }] : []),
    { header: 'Kategori', key: 'kategori', sortable: true },
    { header: 'Agen', key: 'agen' },
    { header: 'Status', key: 'status' },
    { header: '', key: 'aksi', align: 'right' },
  ];

  const sel = (l, key) => {
    if (key === 'nama') {
      return (
        <div className="min-w-0">
          <button type="button" onClick={() => navigate(`/landing-page/${l.id}/ubah`)} className="text-left font-medium text-neutral-900 hover:text-primary-600">
            {l.nama}
          </button>
          <p className="font-mono text-xs text-neutral-500">/landing/{l.slug}</p>
        </div>
      );
    }
    if (key === 'kategori') {
      return (
        <div className="flex flex-wrap items-center gap-2">
          <span className="whitespace-nowrap text-neutral-700">{labelKategori(l.kategori)}</span>
          {l.jadi_default && <Badge variant="info">Default</Badge>}
        </div>
      );
    }
    if (key === 'agen') {
      if (!l.agen) return <span className="text-neutral-400">-</span>;
      return (
        <div className="min-w-0">
          <p className="text-neutral-800">{l.agen.nama_lengkap}</p>
          {l.agen.kode_referral && <p className="font-mono text-xs text-neutral-500">{l.agen.kode_referral}</p>}
        </div>
      );
    }
    if (key === 'status') {
      return l.status === 'tayang' ? <Badge variant="success">Published</Badge> : <Badge variant="warning">Draft</Badge>;
    }
    if (key === 'aksi') {
      return (
        <div className="flex items-center justify-end gap-1">
          {l.status === 'tayang' && l.tautan && (
            <Button size="sm" variant="ghost" aria-label="Salin tautan" title="Salin tautan" onClick={() => salin(l)}><Copy size={16} /></Button>
          )}
          <Button size="sm" variant="ghost" aria-label="Hapus landing page" title="Hapus" onClick={() => setHapus(l)}><Trash2 size={16} /></Button>
        </div>
      );
    }
    return l[key];
  };

  return (
    <div className="space-y-6">
      <PageHeader title="Landing Page" actionLabel="+ Tambah Landing Page" onAction={() => navigate(`/landing-page/baru${brandId ? `?brand=${brandId}` : ''}`)} />
      {successMessage && <Alert variant="success" onClose={() => setSuccessMessage(null)}>{successMessage}</Alert>}
      {errorMessage && <Alert variant="error" onClose={() => setErrorMessage(null)}>{errorMessage}</Alert>}

      <DataTable
        columns={kolom}
        data={data}
        loading={loading}
        renderCell={sel}
        searchPlaceholder="Cari landing page"
        emptyMessage="Belum ada landing page."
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
        title="Hapus Landing Page"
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

export default LandingPagePage;
