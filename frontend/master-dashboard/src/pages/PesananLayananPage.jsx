import React, { useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import PageHeader from 'shared/ui/PageHeader';
import Badge from 'shared/ui/Badge';
import Alert from 'shared/ui/Alert';
import DataTable from 'shared/ui/DataTable';
import SegmentedTabs from 'shared/ui/SegmentedTabs';
import CustomDropdown from 'shared/ui/CustomDropdown';
import { money, dateLabel } from 'shared';
import { AuthContext } from '../context/AuthContext';
import { STATUS_PESANAN, listPesananLayanan } from '../api/layanan';
import { listBrandOptions } from '../api/brands';

const valueOf = (v) => (v?.target ? v.target.value : v);
const TAB = [
  { id: '', label: 'Semua' },
  { id: 'menunggu_pembayaran', label: 'Menunggu pembayaran' },
  { id: 'diproses', label: 'Diproses' },
  { id: 'selesai', label: 'Selesai' },
  { id: 'batal', label: 'Batal' },
];

// Pesanan Layanan: semua pesanan layanan per brand, terbaru dulu.
const PesananLayananPage = () => {
  const navigate = useNavigate();
  const location = useLocation();
  const { isHolding } = useContext(AuthContext);
  const [searchParams, setSearchParams] = useSearchParams();
  const brandId = isHolding ? searchParams.get('brand') || '' : '';
  const status = searchParams.get('status') || '';
  const [brands, setBrands] = useState([]);
  const [data, setData] = useState([]);
  const [loading, setLoading] = useState(true);
  const [errorMessage, setErrorMessage] = useState(null);
  const [successMessage, setSuccessMessage] = useState(null);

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
      setData(await listPesananLayanan(brandId));
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal memuat pesanan.');
    } finally {
      setLoading(false);
    }
  }, [brandId]);

  useEffect(() => { load(); }, [load]);

  const ubahParam = (key, value) => {
    const next = new URLSearchParams(searchParams);
    if (value) next.set(key, value);
    else next.delete(key);
    setSearchParams(next, { replace: true });
  };

  const hitung = useMemo(() => data.reduce((acc, p) => ({ ...acc, [p.status]: (acc[p.status] || 0) + 1 }), {}), [data]);
  const tampil = useMemo(() => (status ? data.filter((p) => p.status === status) : data), [data, status]);
  const semuaBrand = isHolding && !brandId;

  const kolom = [
    { header: 'ID pesanan', key: 'kode', sortable: true },
    { header: 'Layanan', key: 'nama_layanan', sortable: true },
    { header: 'Pembeli', key: 'akun_nama', sortable: true },
    ...(semuaBrand ? [{ header: 'Brand', key: 'brand_nama' }] : []),
    { header: 'Jumlah', key: 'jumlah', align: 'right' },
    { header: 'Total', key: 'total', align: 'right', sortable: true },
    { header: 'Status', key: 'status' },
    { header: 'Tanggal', key: 'created_at', sortable: true },
  ];

  const sel = (p, key) => {
    if (key === 'kode') {
      return (
        <button type="button" onClick={() => navigate(`/pesanan-layanan/${p.id}`)} className="font-mono text-xs font-medium text-neutral-900 hover:text-primary-600">
          {p.kode}
        </button>
      );
    }
    if (key === 'nama_layanan') return <span className="text-neutral-800">{p.nama_layanan}</span>;
    if (key === 'akun_nama') return <span className="text-neutral-800">{p.akun_nama}</span>;
    if (key === 'jumlah') return <span className="tabular-nums">{p.jumlah}</span>;
    if (key === 'total') return <span className="whitespace-nowrap tabular-nums">{money(p.total)}</span>;
    if (key === 'status') {
      const s = STATUS_PESANAN[p.status];
      return (
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge variant={s?.variant}>{s?.label}</Badge>
          {p.status === 'menunggu_pembayaran' && p.bukti_url && <Badge variant="info">Bukti masuk</Badge>}
        </div>
      );
    }
    if (key === 'created_at') return <span className="whitespace-nowrap text-neutral-700">{dateLabel(p.created_at)}</span>;
    return p[key];
  };

  return (
    <div className="space-y-6">
      <PageHeader title="Pesanan Layanan" actionLabel="+ Catat Pesanan" onAction={() => navigate(`/pesanan-layanan/baru${brandId ? `?brand=${brandId}` : ''}`)} />
      {successMessage && <Alert variant="success" onClose={() => setSuccessMessage(null)}>{successMessage}</Alert>}
      {errorMessage && <Alert variant="error" onClose={() => setErrorMessage(null)}>{errorMessage}</Alert>}

      <SegmentedTabs
        tabs={TAB.map((t) => ({ ...t, count: t.id ? hitung[t.id] || 0 : data.length }))}
        value={status}
        onChange={(v) => ubahParam('status', v)}
      />

      <DataTable
        columns={kolom}
        data={tampil}
        loading={loading}
        renderCell={sel}
        onRowClick={(p) => navigate(`/pesanan-layanan/${p.id}`)}
        searchPlaceholder="Cari ID, layanan, atau pembeli"
        emptyMessage="Belum ada pesanan."
        toolbarActions={isHolding && (
          <CustomDropdown
            value={brandId}
            onChange={(v) => ubahParam('brand', valueOf(v))}
            className="!mb-0 w-44"
            options={[{ value: '', label: 'Semua brand' }, ...brands.map((b) => ({ value: String(b.id), label: b.name }))]}
          />
        )}
      />
    </div>
  );
};

export default PesananLayananPage;
