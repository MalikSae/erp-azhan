import { useEffect, useMemo, useState } from 'react';
import { Clock, FileCheck, Hourglass, UserCheck, XCircle } from 'lucide-react';
import { getFunnelAgen, listBrandOptions } from 'shared';
import Alert from 'shared/ui/Alert';
import Card from 'shared/ui/Card';
import CustomDropdown from 'shared/ui/CustomDropdown';
import PageHeader from 'shared/ui/PageHeader';
import PeriodePicker from 'shared/ui/PeriodePicker';
import StatTile from 'shared/ui/StatTile';
import { TabAgen } from './KelolaAgenPage';

const LABEL_LANGKAH = {
  halaman: 'Lihat halaman',
  form: 'Buka form',
  mulai: 'Mulai isi',
  kirim: 'Kirim',
};

const angka = (n) => new Intl.NumberFormat('id-ID').format(n || 0);
const persen = (a, b) => (b > 0 ? `${Math.round((a / b) * 100)}%` : '-');

const SUMBER = [['agen', 'Agen'], ['landing', 'Landing page'], ['langsung', 'Langsung']];

const rincianSumber = (s) => (s ? `Agen ${angka(s.agen)} · Landing ${angka(s.landing)} · Langsung ${angka(s.langsung)}` : undefined);

function lamaAktif(jam) {
  if (jam == null) return '-';
  if (jam < 24) return `${angka(Math.round(jam))} jam`;
  return `${(jam / 24).toLocaleString('id-ID', { maximumFractionDigits: 1 })} hari`;
}

// Tab Funnel di menu Agen: tahap web (halaman sampai kirim) dari situs publik, lalu nasib pengajuan.
export default function FunnelAgenPage({ showBrandColumn = false }) {
  const [brands, setBrands] = useState([]);
  const [brandId, setBrandId] = useState('');
  // preset kosong = 30 hari terakhir (bawaan server).
  const [periode, setPeriode] = useState({ preset: '', dari: '', sampai: '' });
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    if (showBrandColumn) listBrandOptions().then((b) => setBrands(b || [])).catch(() => {});
  }, [showBrandColumn]);

  useEffect(() => {
    let batal = false;
    setLoading(true);
    setError('');
    getFunnelAgen({ brandId, dari: periode.dari, sampai: periode.sampai })
      .then((d) => { if (!batal) setData(d); })
      .catch(() => { if (!batal) { setData(null); setError('Funnel gagal dimuat. Coba lagi.'); } })
      .finally(() => { if (!batal) setLoading(false); });
    return () => { batal = true; };
  }, [brandId, periode]);

  const langkah = data?.langkah || [];
  const puncak = langkah[0]?.total || 0;
  const p = data?.pengajuan;
  const aktif = p ? p.aktif_bayar + p.aktif_dp + p.aktif_admin : 0;
  const rincianAktif = useMemo(() => {
    if (!p) return '';
    return [p.aktif_bayar && `${angka(p.aktif_bayar)} bayar`, p.aktif_dp && `${angka(p.aktif_dp)} DP`, p.aktif_admin && `${angka(p.aktif_admin)} admin`]
      .filter(Boolean).join(' · ');
  }, [p]);

  return (
    <div className="space-y-6">
      <PageHeader title="Agen" />
      <TabAgen tab="funnel" />

      <div className="flex flex-wrap items-center gap-2">
        <PeriodePicker value={periode} onChange={setPeriode} labelSemua="30 hari terakhir" className="w-48" />
        {showBrandColumn && brands.length > 0 && (
          <CustomDropdown
            value={brandId}
            onChange={(v) => setBrandId(v?.target ? v.target.value : v)}
            className="!mb-0 w-44"
            placeholder="Semua Brand"
            options={[{ value: '', label: 'Semua Brand' }, ...brands.map((b) => ({ value: String(b.id), label: b.name }))]}
          />
        )}
      </div>

      {error && <Alert variant="error" message={error} />}

      <div className={`grid gap-6 lg:grid-cols-5 ${loading ? 'opacity-60' : ''}`}>
        <Card className="lg:col-span-3">
          <h2 className="font-heading text-base md:text-lg font-semibold text-neutral-900">Tahapan Web</h2>
          <ol className="mt-4 space-y-4">
            {langkah.map((s, i) => {
              const sebelum = i > 0 ? langkah[i - 1].total : 0;
              const lebar = puncak > 0 ? Math.max(2, Math.round((s.total / puncak) * 100)) : 0;
              return (
                <li key={s.langkah}>
                  <div className="flex items-baseline justify-between gap-3">
                    <span className="font-body text-sm font-medium text-neutral-900">{LABEL_LANGKAH[s.langkah] || s.langkah}</span>
                    <span className="font-body text-sm tabular-nums text-neutral-900">
                      <span className="font-semibold">{angka(s.total)}</span>
                      {i > 0 && <span className="ml-2 text-xs text-neutral-500">{persen(s.total, sebelum)}</span>}
                    </span>
                  </div>
                  <div className="mt-1.5 h-2 rounded-full bg-neutral-100">
                    <div className="h-2 rounded-full bg-primary-500" style={{ width: `${lebar}%` }} />
                  </div>
                  <div className="mt-1 font-body text-xs text-neutral-500">{rincianSumber(s)}</div>
                </li>
              );
            })}
          </ol>
        </Card>

        <div className="grid grid-cols-2 gap-4 lg:col-span-2 content-start">
          <StatTile icon={FileCheck} label="Pengajuan" value={p ? angka(p.masuk) : '-'} />
          <StatTile icon={UserCheck} variant="success" label="Aktif" value={p ? angka(aktif) : '-'} hint={rincianAktif || undefined} />
          <StatTile icon={Hourglass} variant="warning" label="Menunggu" value={p ? angka(p.menunggu) : '-'} />
          <StatTile icon={XCircle} variant="danger" label="Ditolak" value={p ? angka(p.ditolak) : '-'} />
          <div className="col-span-2">
            <StatTile icon={Clock} label="Median sampai aktif" value={lamaAktif(data?.median_jam_aktif)} />
          </div>
          <Card className="col-span-2 !p-0 overflow-hidden">
            <table className="w-full font-body text-sm">
              <thead>
                <tr className="border-b border-neutral-200 bg-neutral-50 text-left text-xs font-medium text-neutral-600">
                  <th className="px-4 py-2.5">Sumber</th>
                  <th className="px-4 py-2.5 text-right">Pengajuan</th>
                  <th className="px-4 py-2.5 text-right">Aktif</th>
                </tr>
              </thead>
              <tbody>
                {SUMBER.map(([kunci, label]) => (
                  <tr key={kunci} className="border-b border-neutral-100 last:border-0">
                    <td className="px-4 py-2.5 text-neutral-900">{label}</td>
                    <td className="px-4 py-2.5 text-right tabular-nums text-neutral-700">{angka(p?.masuk_sumber?.[kunci])}</td>
                    <td className="px-4 py-2.5 text-right tabular-nums text-neutral-700">{angka(p?.aktif_sumber?.[kunci])}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Card>
        </div>
      </div>

      <Card className="!p-0 overflow-hidden">
        <h2 className="px-5 pt-5 font-heading text-base md:text-lg font-semibold text-neutral-900">Landing Page</h2>
        {(data?.landing || []).length === 0 ? (
          <p className="px-5 pb-5 pt-2 font-body text-sm text-neutral-400">Belum ada kunjungan</p>
        ) : (
          <div className="mt-3 overflow-x-auto">
            <table className="w-full font-body text-sm">
              <thead>
                <tr className="border-y border-neutral-200 bg-neutral-50 text-left text-xs font-medium text-neutral-600">
                  <th className="px-5 py-2.5">Nama</th>
                  <th className="px-5 py-2.5 text-right">Lihat</th>
                  <th className="px-5 py-2.5 text-right">Kirim</th>
                  <th className="px-5 py-2.5 text-right">Aktif</th>
                  <th className="px-5 py-2.5 text-right">Konversi</th>
                </tr>
              </thead>
              <tbody>
                {data.landing.map((x) => (
                  <tr key={x.landing_page_id} className="border-b border-neutral-100 last:border-0">
                    <td className="px-5 py-3 text-neutral-900">{x.nama}</td>
                    <td className="px-5 py-3 text-right tabular-nums text-neutral-700">{angka(x.halaman)}</td>
                    <td className="px-5 py-3 text-right tabular-nums text-neutral-700">{angka(x.kirim)}</td>
                    <td className="px-5 py-3 text-right tabular-nums text-neutral-700">{angka(x.aktif)}</td>
                    <td className="px-5 py-3 text-right tabular-nums font-semibold text-neutral-900">{persen(x.kirim, x.halaman)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Card className="!p-0 overflow-hidden">
        <h2 className="px-5 pt-5 font-heading text-base md:text-lg font-semibold text-neutral-900">UTM</h2>
        {(data?.utm || []).length === 0 ? (
          <p className="px-5 pb-5 pt-2 font-body text-sm text-neutral-400">Belum ada kunjungan ber-UTM</p>
        ) : (
          <div className="mt-3 overflow-x-auto">
            <table className="w-full font-body text-sm">
              <thead>
                <tr className="border-y border-neutral-200 bg-neutral-50 text-left text-xs font-medium text-neutral-600">
                  <th className="px-5 py-2.5">Source</th>
                  <th className="px-5 py-2.5">Medium</th>
                  <th className="px-5 py-2.5">Campaign</th>
                  <th className="px-5 py-2.5 text-right">Lihat</th>
                  <th className="px-5 py-2.5 text-right">Kirim</th>
                  <th className="px-5 py-2.5 text-right">Konversi</th>
                </tr>
              </thead>
              <tbody>
                {data.utm.map((x) => (
                  <tr key={`${x.utm_source}|${x.utm_medium}|${x.utm_campaign}`} className="border-b border-neutral-100 last:border-0">
                    <td className="px-5 py-3 text-neutral-900">{x.utm_source || '-'}</td>
                    <td className="px-5 py-3 text-neutral-700">{x.utm_medium || '-'}</td>
                    <td className="px-5 py-3 text-neutral-700">{x.utm_campaign || '-'}</td>
                    <td className="px-5 py-3 text-right tabular-nums text-neutral-700">{angka(x.halaman)}</td>
                    <td className="px-5 py-3 text-right tabular-nums text-neutral-700">{angka(x.kirim)}</td>
                    <td className="px-5 py-3 text-right tabular-nums font-semibold text-neutral-900">{persen(x.kirim, x.halaman)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}
