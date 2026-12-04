import React, { useState, useEffect, useMemo, useContext } from 'react';
import { AuthContext } from '../context/AuthContext';
import BrandLabel from 'shared/ui/BrandLabel';
import { Pencil, Trash2 } from 'lucide-react';
import PageHeader from 'shared/ui/PageHeader';
import DataTable from 'shared/ui/DataTable';
import SegmentedTabs from 'shared/ui/SegmentedTabs';
import Button from 'shared/ui/Button';
import Modal from 'shared/ui/Modal';
import Input from 'shared/ui/Input';
import Toggle from 'shared/ui/Toggle';
import Select from 'shared/ui/Select';
import Alert from 'shared/ui/Alert';
import LoadingSpinner from 'shared/ui/LoadingSpinner';
import ActionMenu from 'shared/ui/ActionMenu';
import Badge from 'shared/ui/Badge';
import Checkbox from 'shared/ui/Checkbox';
import NamaBarisButton from '../components/master/NamaBarisButton';
import { listCategories, createCategory, updateCategory, deleteCategory } from '../api/categories';
import { listBrandOptions } from '../api/brands';
import { listPerlengkapanItems, getCategoryPerlengkapan, putCategoryPerlengkapan } from '../api/perlengkapan';
import PerlengkapanSetEditor from '../components/PerlengkapanSetEditor';
import { StatusChip } from '../components/penggunaUi';
import { isBadgeHex, badgeTextColor } from '../lib/badgeColors';
import BadgeColorField from '../components/BadgeColorField';

// Slug kategori low cost; sama dengan category.SlugLowCost di ERP.
const SLUG_LOW_COST = 'hemat';

const initialForm = {
  name: '',
  slug: '',
  badge_color: '',
  seo_tier: '',
  is_active: true,
  brand_ids: [],
  // DP dan komisi untuk semua paket kategori ini (digit saja); kosong = ikut bawaan brand, 0 = tanpa komisi.
  minimal_dp: '',
  minimal_booking_seat: '',
  batas_booking_seat_hari: '',
  batas_pelunasan_hari: '',
  nominal_komisi_langsung: '',
  nominal_komisi_pelunasan: '',
  nominal_bonus_pembinaan: ''
};

const KETENTUAN_GROUPS = [
  {
    title: 'Tahap Bayar',

    fields: [
      { name: 'minimal_dp', label: 'Minimal DP (Rp/pax)' },
      { name: 'minimal_booking_seat', label: 'Booking Seat (Rp/pax)' },
      { name: 'batas_booking_seat_hari', label: 'Batas Booking Seat (H-)', hari: true },
      { name: 'batas_pelunasan_hari', label: 'Batas pelunasan (H-)', hari: true },
    ],
  },
  {
    title: 'Komisi',
    fields: [
      { name: 'nominal_komisi_langsung', label: 'Komisi langsung' },
      { name: 'nominal_komisi_pelunasan', label: 'Komisi pelunasan' },
      { name: 'nominal_bonus_pembinaan', label: 'Bonus pembinaan upline' },
    ],
  },
];
const KETENTUAN_NAMES = KETENTUAN_GROUPS.flatMap((g) => g.fields.map((f) => f.name));
const keDigit = (v) => (v === null || v === undefined ? '' : String(Math.round(Number(v))));
const keRibuan = (v) => (v === '' ? '' : Number(v).toLocaleString('id-ID'));
const keNominal = (v) => (v === '' ? null : Number(v));

const SEO_TIER_LABELS = { hemat: 'Hemat', reguler: 'Reguler', comfort: 'Comfort', premium: 'Premium' };

// Brand: titik warna + nama (gaya sama dengan daftar Paket).
const BrandChip = ({ name, color }) => <BrandLabel name={name} color={color} />;

const CategoriesPage = () => {
  // Peran lihat-saja (masterdata.view) boleh membuka halaman ini; tombol ubah hanya untuk masterdata.edit.
  const { hasPermission } = useContext(AuthContext);
  const canEdit = hasPermission('masterdata.edit');
  const [categories, setCategories] = useState([]);
  const [brands, setBrands] = useState([]);
  const [isLoading, setIsLoading] = useState(true);
  const [errorMessage, setErrorMessage] = useState(null);
  const [activeTab, setActiveTab] = useState('all');

  const [isModalOpen, setIsModalOpen] = useState(false);
  const [editingCategory, setEditingCategory] = useState(null);
  const kunciLowCost = editingCategory?.slug === SLUG_LOW_COST;
  const [formData, setFormData] = useState(initialForm);
  const [formErrors, setFormErrors] = useState(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  // Isi perlengkapan bawaan kategori (dipakai semua paket kategori ini, kecuali ditimpa per paket).
  const [perlCatalog, setPerlCatalog] = useState([]);
  const [perlItems, setPerlItems] = useState([]);
  // Status pemuatan set perlengkapan di modal: 'siap' | 'memuat' | 'gagal'. Set hanya disimpan saat 'siap',
  // supaya set yang belum atau gagal dimuat tidak tertimpa daftar kosong.
  const [perlStatus, setPerlStatus] = useState('siap');

  const [deleteConfirmId, setDeleteConfirmId] = useState(null);
  const [isDeleting, setIsDeleting] = useState(false);

  const fetchData = async () => {
    setIsLoading(true);
    setErrorMessage(null);
    try {
      const [catData, brandData] = await Promise.all([
        listCategories(),
        // Gagal memuat brand tidak boleh menggagalkan daftar kategori.
        listBrandOptions().catch(() => [])
      ]);
      setCategories(catData || []);
      setBrands(brandData || []);
    } catch (error) {
      const msg = error.response?.data?.error || "Data kategori paket gagal dimuat. Coba lagi.";
      setErrorMessage(msg);
    } finally {
      setIsLoading(false);
    }
  };

  useEffect(() => {
    fetchData();
  }, []);

  const counts = useMemo(() => ({
    all: categories.length,
    active: categories.filter(c => c.is_active).length,
    inactive: categories.filter(c => !c.is_active).length,
  }), [categories]);

  const rows = useMemo(() => categories
    .filter(c => activeTab === 'all' || (activeTab === 'active' ? c.is_active : !c.is_active))
    // Kolom bantu pencarian: nama brand ikut bisa dicari.
    .map(c => ({ ...c, _cari: (c.brands || []).map(b => b.name).join(' ') })), [categories, activeTab]);

  const tabs = [
    { id: 'all', label: 'Semua', count: counts.all },
    { id: 'active', label: 'Aktif', count: counts.active },
    { id: 'inactive', label: 'Nonaktif', count: counts.inactive },
  ];

  const toSetRows = (rows) => (rows || []).map((r) => ({ perlengkapan_item_id: r.perlengkapan_item_id, qty: r.qty, untuk: r.untuk || 'semua' }));

  const handleOpenModal = (cat = null) => {
    setPerlItems([]);
    listPerlengkapanItems().then((d) => setPerlCatalog(d || [])).catch(() => setPerlCatalog([]));
    if (cat) {
      setPerlStatus('memuat');
      getCategoryPerlengkapan(cat.id)
        .then((d) => { setPerlItems(toSetRows(d?.items)); setPerlStatus('siap'); })
        .catch(() => { setPerlItems([]); setPerlStatus('gagal'); });
    } else {
      setPerlStatus('siap');
    }
    if (cat) {
      setEditingCategory(cat);
      setFormData({
        name: cat.name || '',
        slug: cat.slug || '',
        badge_color: cat.badge_color || '',
        seo_tier: cat.seo_tier || '',
        is_active: cat.is_active !== undefined ? cat.is_active : true,
        brand_ids: cat.brands ? cat.brands.map(b => b.id) : [],
        ...Object.fromEntries(KETENTUAN_NAMES.map((n) => [n, keDigit(cat[n])]))
      });
    } else {
      setEditingCategory(null);
      setFormData(initialForm);
    }
    setFormErrors(null);
    setIsModalOpen(true);
  };

  const handleCloseModal = () => {
    if (!isSubmitting) {
      setIsModalOpen(false);
      setEditingCategory(null);
      setFormData(initialForm);
    }
  };

  const handleChange = (e) => {
    const { name, value, type, checked } = e.target;
    setFormData(prev => ({
      ...prev,
      [name]: type === 'checkbox' ? checked : value
    }));
  };

  const handleBrandCheckboxChange = (brandId, checked) => {
    setFormData(prev => {
      const current = [...prev.brand_ids];
      if (checked) {
        if (!current.includes(brandId)) current.push(brandId);
      } else {
        const idx = current.indexOf(brandId);
        if (idx > -1) current.splice(idx, 1);
      }
      return { ...prev, brand_ids: current };
    });
  };

  const handleSelectAllBrands = (select) => {
    setFormData(prev => ({
      ...prev,
      brand_ids: select ? brands.map(b => b.id) : []
    }));
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    setFormErrors(null);
    if (formData.brand_ids.length === 0) {
      setFormErrors('Pilih minimal satu brand untuk kategori ini.');
      return;
    }
    setIsSubmitting(true);

    try {
      const payload = {
        name: formData.name.trim(),
        slug: formData.slug.trim(),
        badge_color: formData.badge_color || null,
        seo_tier: formData.seo_tier || null,
        is_active: formData.is_active,
        brand_ids: formData.brand_ids,
        ...Object.fromEntries(KETENTUAN_NAMES.map((n) => [n, keNominal(formData[n])]))
      };

      let categoryId = editingCategory?.id;
      if (editingCategory) {
        await updateCategory(editingCategory.id, payload);
      } else {
        const created = await createCategory(payload);
        categoryId = created?.id;
        // Kategori sudah tersimpan: simpan berikutnya di modal ini harus mengubahnya, bukan membuat lagi.
        if (created) setEditingCategory(created);
      }
      // Set perlengkapan disimpan lewat panggilan kedua. Bila gagal, kategorinya sendiri sudah tersimpan,
      // jadi pesannya harus mengatakan itu dan modal tetap terbuka untuk dicoba lagi.
      if (categoryId && perlStatus === 'siap') {
        try {
          await putCategoryPerlengkapan(
            categoryId,
            perlItems.map((r) => ({ perlengkapan_item_id: r.perlengkapan_item_id, qty: Number(r.qty) || 1, untuk: r.untuk || 'semua' })),
          );
        } catch (error) {
          const sebab = error.response?.data?.error;
          setFormErrors(`Kategori sudah tersimpan, tetapi set perlengkapan gagal disimpan${sebab ? `: ${sebab}` : '.'} Simpan lagi untuk mencoba ulang.`);
          fetchData();
          return;
        }
      }

      handleCloseModal();
      fetchData();
    } catch (error) {
      const msg = error.response?.data?.error || "Data gagal disimpan. Coba lagi.";
      setFormErrors(msg);
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleDelete = async () => {
    if (!deleteConfirmId) return;
    setIsDeleting(true);
    try {
      await deleteCategory(deleteConfirmId);
      setDeleteConfirmId(null);
      fetchData();
    } catch (error) {
      const msg = error.response?.data?.error || "Kategori gagal dihapus. Coba lagi.";
      setErrorMessage(msg);
      setDeleteConfirmId(null);
    } finally {
      setIsDeleting(false);
    }
  };

  const columns = [
    { header: 'Kategori', key: 'name', sortable: true },
    { header: 'Badge', key: 'badge_color' },
    { header: 'Tier SEO', key: 'seo_tier' },
    { header: 'Brand Berlaku', key: 'brands' },
    { header: 'Jumlah Paket', key: 'package_count', sortable: true },
    { header: 'Status', key: 'is_active', sortable: true },
    ...(canEdit ? [{ header: 'Aksi', key: 'aksi' }] : []),
  ];

  const renderCell = (row, key) => {
    if (key === 'name') {
      return (
        <div className="min-w-0">
          <NamaBarisButton disabled={!canEdit} onClick={() => handleOpenModal(row)}>{row.name}</NamaBarisButton>
          <div className="text-xs font-body text-neutral-400 truncate">/{row.slug}</div>
        </div>
      );
    }

    if (key === 'badge_color') {
      const hex = isBadgeHex(row.badge_color) ? row.badge_color : null;
      return hex ? (
        <span className="inline-block rounded px-2.5 py-0.5 text-xs font-semibold" style={{ backgroundColor: hex, color: badgeTextColor(hex) }}>{row.name}</span>
      ) : (
        <span className="text-xs text-neutral-400 font-body">Otomatis</span>
      );
    }

    if (key === 'seo_tier') {
      return row.seo_tier
        ? <Badge variant="neutral">{SEO_TIER_LABELS[row.seo_tier] || row.seo_tier}</Badge>
        : <span className="text-xs text-neutral-400 font-body">Belum dipetakan</span>;
    }

    if (key === 'brands') {
      if (!row.brands || row.brands.length === 0) {
        return <span className="text-xs text-neutral-400 font-body">Belum ada brand</span>;
      }
      return (
        <div className="flex flex-wrap gap-1.5 max-w-sm">
          {row.brands.map(b => (
            <BrandChip
              key={b.id}
              name={b.name}
              color={b.primary_color || brands.find(item => item.id === b.id)?.primary_color}
            />
          ))}
        </div>
      );
    }

    if (key === 'package_count') {
      return <span className="text-sm font-body text-neutral-700 whitespace-nowrap">{row.package_count || 0} paket</span>;
    }

    if (key === 'is_active') return <StatusChip active={row.is_active} />;

    if (key === 'aksi') {
      const used = (row.package_count || 0) > 0;
      // Kategori low cost (slug hemat) dipakai app Hana: tidak bisa dihapus, hanya diganti nama.
      const lowCost = row.slug === SLUG_LOW_COST;
      const menuItems = [
        { label: 'Edit', icon: Pencil, tooltip: 'Edit Kategori', onClick: () => handleOpenModal(row) },
        ...(lowCost || used ? [] : [{
          label: 'Hapus',
          icon: Trash2,
          danger: true,
          tooltip: 'Hapus Kategori',
          onClick: () => setDeleteConfirmId(row.id),
        }]),
      ];
      return <ActionMenu items={menuItems} align="right" />;
    }

    return row[key];
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Kategori"
        {...(canEdit ? { actionLabel: "+ Tambah Kategori", onAction: () => handleOpenModal() } : {})}
      />

      {errorMessage && (
        <Alert variant="error" onClose={() => setErrorMessage(null)}>
          {errorMessage}
        </Alert>
      )}

      {isLoading ? (
        <LoadingSpinner variant="card" />
      ) : (
        <DataTable
          columns={columns}
          data={rows}
          itemsPerPage={15}
          emptyMessage="Belum ada kategori."
          searchPlaceholder="Cari nama, slug, atau brand..."
          toolbarLeading={<SegmentedTabs tabs={tabs} value={activeTab} onChange={setActiveTab} />}
          renderCell={renderCell}
        />
      )}

      {/* Modal Tambah / Edit */}
      <Modal
        isOpen={isModalOpen}
        onClose={handleCloseModal}
        title={editingCategory ? "Edit Kategori" : "Tambah Kategori"}
        size="lg"
        footer={(
          <>
            <Button type="button" variant="secondary" onClick={handleCloseModal} disabled={isSubmitting}>
              Batal
            </Button>
            <Button
              type="submit"
              form="form-kategori"
              variant="primary"
              isLoading={isSubmitting}
              disabled={perlStatus === 'memuat'}
            >
              Simpan
            </Button>
          </>
        )}
      >
        <form id="form-kategori" onSubmit={handleSubmit} className="space-y-4">
          {formErrors && <Alert variant="error">{formErrors}</Alert>}

          <Input
            label="Nama kategori"
            name="name"
            value={formData.name}
            onChange={handleChange}
            placeholder="Reguler"
            required
          />

          <Input
            label="Slug URL"
            name="slug"
            value={formData.slug}
            onChange={handleChange}
            placeholder="otomatis jika kosong"
            disabled={kunciLowCost}
          />

          <Select
            label="Tier SEO"
            className="!mb-0"
            name="seo_tier"
            value={formData.seo_tier}
            onChange={handleChange}
            placeholder={null}
            disabled={kunciLowCost}
          >
            <option value="">Belum dipetakan</option>
            <option value="hemat">Hemat</option>
            <option value="reguler">Reguler</option>
            <option value="comfort">Comfort</option>
            <option value="premium">Premium</option>
          </Select>

          {/* Tahap bayar dan komisi semua paket kategori ini; kosong = ikut bawaan brand (migrasi 170, 173) */}
          {KETENTUAN_GROUPS.map((group) => (
            <div key={group.title} className="space-y-2 pt-1 border-t border-neutral-100">
              <div className="text-xs font-semibold text-neutral-800 font-heading">{group.title}</div>
              <div className={`grid grid-cols-1 gap-4 ${group.fields.length === 4 ? 'sm:grid-cols-2' : 'sm:grid-cols-3'}`}>
                {group.fields.map(({ name, label, hari }) => (
                  <Input
                    key={name}
                    label={label}
                    className="!mb-0"
                    name={name}
                    value={hari ? formData[name] : keRibuan(formData[name])}
                    onChange={(e) => {
                      const digit = e.target.value.replace(/\D/g, '');
                      setFormData(prev => ({ ...prev, [name]: hari ? digit.slice(0, 3) : digit }));
                    }}
                    placeholder="Ikut brand"
                    inputMode="numeric"
                  />
                ))}
              </div>
            </div>
          ))}

          {/* Warna badge */}
          <div className="space-y-2 pt-1 border-t border-neutral-100">
            <div className="text-xs font-semibold text-neutral-800 font-heading">Warna badge</div>
            <BadgeColorField
              value={formData.badge_color}
              label={formData.name.trim()}
              onChange={(hex) => setFormData(prev => ({ ...prev, badge_color: hex }))}
            />
          </div>

          {/* Checklist Brand */}
          <div className="space-y-2 pt-1 border-t border-neutral-100">
            <div className="flex items-center justify-between">
              <div className="text-xs font-semibold text-neutral-800 font-heading">
                Brand
              </div>
              <div className="flex items-center gap-2 text-xs">
                <button
                  type="button"
                  onClick={() => handleSelectAllBrands(true)}
                  className="cursor-pointer font-medium text-neutral-900 underline underline-offset-2 decoration-neutral-300 hover:decoration-neutral-900"
                >
                  Pilih semua
                </button>
                <span className="text-neutral-300">|</span>
                <button
                  type="button"
                  onClick={() => handleSelectAllBrands(false)}
                  className="text-neutral-500 hover:text-neutral-700 font-medium cursor-pointer"
                >
                  Kosongkan
                </button>
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 p-3 bg-neutral-50 rounded-lg border border-neutral-200">
              {brands.map(b => (
                <Checkbox
                  key={b.id}
                  id={`brand-${b.id}`}
                  label={b.name}
                  checked={formData.brand_ids.includes(b.id)}
                  onChange={(checked) => handleBrandCheckboxChange(b.id, checked)}
                  className="p-1.5 rounded hover:bg-white transition-colors"
                />
              ))}
            </div>
          </div>

          {/* Isi perlengkapan bawaan */}
          <div className="space-y-2 pt-3 border-t border-neutral-100">
            <div className="text-xs font-semibold text-neutral-800 font-heading">Perlengkapan bawaan</div>
            {perlStatus === 'memuat' && <LoadingSpinner variant="inline" />}
            {perlStatus === 'gagal' && (
              <Alert variant="warning">Set perlengkapan gagal dimuat.</Alert>
            )}
            {perlStatus === 'siap' && (
              <PerlengkapanSetEditor catalog={perlCatalog} value={perlItems} onChange={setPerlItems} />
            )}
          </div>

          <div className="pt-3 border-t border-neutral-100 flex items-center justify-between">
            <div className="text-xs font-semibold text-neutral-800 font-heading">Status aktif</div>
            <Toggle
              id="is_active"
              name="is_active"
              checked={formData.is_active}
              onChange={handleChange}
              disabled={kunciLowCost}
            />
          </div>
        </form>
      </Modal>

      {/* Modal Hapus */}
      <Modal
        isOpen={!!deleteConfirmId}
        onClose={() => !isDeleting && setDeleteConfirmId(null)}
        title="Hapus Kategori"
        size="sm"
        footer={(
          <>
            <Button variant="secondary" onClick={() => setDeleteConfirmId(null)} disabled={isDeleting}>
              Batal
            </Button>
            <Button variant="danger" onClick={handleDelete} isLoading={isDeleting}>
              Hapus
            </Button>
          </>
        )}
      >
        <p className="font-body text-sm text-neutral-700">
          Hapus kategori paket ini? Data tidak bisa dikembalikan.
        </p>
      </Modal>
    </div>
  );
};

export default CategoriesPage;
