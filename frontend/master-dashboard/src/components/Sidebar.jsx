import React, { useContext, useEffect, useMemo, useState } from 'react';
import { NavLink, useLocation } from 'react-router-dom';
import {
  LayoutDashboard,
  Package,
  FolderTree,
  Hotel,
  Plane,
  MapPin,
  Users,
  CalendarDays,
  CreditCard,
  Boxes,
  Building2,
  History, PackageCheck,
  UserCog,
  ChevronDown,
  UserCheck,
  UserRound,
  Wallet,
  Megaphone,
  Sparkles,
  BookOpen,
  GalleryHorizontal,
  PanelTop,
  Landmark,
  ShoppingBag,
  ReceiptText,
} from 'lucide-react';
import { AuthContext } from '../context/AuthContext';
import { listPerubahanJamaah, EVENT_PERUBAHAN_JAMAAH, listPencairanAdmin, EVENT_PENCAIRAN_KOMISI } from 'shared';
import { useJumlahPengajuanAgen } from '../utils/pengajuanAgen';
import KaabaIcon from '../../../shared/src/components/icons/KaabaIcon';

const Sidebar = ({ isOpen, closeDrawer }) => {
  const { hasPermission, isHolding, brandInfo } = useContext(AuthContext);
  // Admin brand: tampilkan ikon/logo brand bila ada, jika tidak pakai ikon Ka'bah bawaan.
  const [brandIconFailed, setBrandIconFailed] = useState(false);
  const rawIcon = isHolding ? null : (brandInfo?.icon_url || brandInfo?.logo_url);
  const brandIconSrc = rawIcon && !brandIconFailed
    ? (rawIcon.startsWith('http') ? rawIcon : `${import.meta.env.VITE_API_BASE_URL || 'http://localhost:9090'}${rawIcon.startsWith('/') ? '' : '/'}${rawIcon}`)
    : null;
  // Akordeon: semua grup tertutup secara default dan hanya satu grup yang
  // terbuka pada satu waktu.
  const [openGroup, setOpenGroup] = useState(null);

  // Grup yang berisi halaman aktif dibuka otomatis saat pindah halaman,
  // agar menu aktif selalu terlihat (tetap bisa ditutup manual).
  const location = useLocation();
  useEffect(() => {
    const aktif = menuGroups.find((g) =>
      g.items.some((item) => location.pathname === item.path || location.pathname.startsWith(`${item.path}/`))
    );
    if (aktif) setOpenGroup(aktif.name);
  }, [location.pathname]);

  // Jumlah perubahan data jamaah yang menunggu persetujuan, tampil sebagai angka kecil di menu Jamaah
  // (antreannya ada di tab "Menunggu persetujuan" halaman itu).
  const bolehSetujui = hasPermission('jamaah.perubahan.approve');
  const [menungguJamaah, setMenungguJamaah] = useState(0);
  useEffect(() => {
    if (!bolehSetujui) return;
    let batal = false;
    const hitung = () => listPerubahanJamaah().then((d) => { if (!batal) setMenungguJamaah(d.length); }).catch(() => {});
    hitung();
    // Angka ikut berubah begitu pengajuan diputuskan, tanpa menunggu pindah halaman.
    window.addEventListener(EVENT_PERUBAHAN_JAMAAH, hitung);
    return () => {
      batal = true;
      window.removeEventListener(EVENT_PERUBAHAN_JAMAAH, hitung);
    };
  }, [bolehSetujui, location.pathname]);

  // Jumlah pengajuan pencairan komisi yang menunggu keputusan, tampil di menu Pencairan Komisi.
  const bolehCairkan = hasPermission('agen.payout.approve');
  const [menungguPencairan, setMenungguPencairan] = useState(0);
  useEffect(() => {
    if (!bolehCairkan) return;
    let batal = false;
    const hitung = () => listPencairanAdmin({ status: 'pending' }).then((d) => { if (!batal) setMenungguPencairan((d || []).length); }).catch(() => {});
    hitung();
    window.addEventListener(EVENT_PENCAIRAN_KOMISI, hitung);
    return () => {
      batal = true;
      window.removeEventListener(EVENT_PENCAIRAN_KOMISI, hitung);
    };
  }, [bolehCairkan, location.pathname]);

  // Menu Komisi membuka tab pertama yang boleh dilihat pengguna.
  const alamatKomisi = bolehCairkan ? '/komisi' : '/agen/komisi';
  // Jumlah baris antrean pengajuan agen, tampil di menu Agen (antreannya di tab Pengajuan).
  const menungguPengajuanAgen = useJumlahPengajuanAgen(hasPermission('agen.approve'));

  // Angka kecil di kanan item menu: path -> { jumlah, keterangan }.
  const penanda = {
    '/jamaah': { jumlah: menungguJamaah, keterangan: 'perubahan data menunggu persetujuan' },
    '/agen': { jumlah: menungguPengajuanAgen || 0, keterangan: 'pengajuan agen menunggu keputusan' },
    [alamatKomisi]: { jumlah: menungguPencairan, keterangan: 'pengajuan pencairan menunggu keputusan' },
  };

  const toggleGroup = (groupName) => {
    setOpenGroup((prev) => (prev === groupName ? null : groupName));
  };

  // Tiap item punya `perm` (izin yang dibutuhkan); item tanpa izin yang cocok disembunyikan,
  // dan grup tanpa item tidak ditampilkan. Penegakan sebenarnya ada di API.
  const allGroups = [
    {
      name: 'Jamaah & Booking',
      items: [
        { name: 'Jamaah', path: '/jamaah', icon: Users, perm: 'jamaah.view' },
        { name: 'Booking', path: '/bookings', icon: CalendarDays, perm: 'booking.view' },
        { name: 'Pembayaran', path: '/payments', icon: CreditCard, perm: 'payment.view' },
      ],
    },
    {
      // Akun (orang yang bisa booking), agen (akun yang ikut program keagenan), dan komisinya.
      name: 'Akun & Agen',
      items: [
        // Satu menu per benda. `cocok` menentukan kapan menu aktif, karena alamat lama dipertahankan:
        // /agen/komisi milik menu Komisi.
        { name: 'Akun', path: '/akun', icon: UserRound, perm: 'akun.view', cocok: (p) => p === '/akun' || p.startsWith('/akun/') },
        { name: 'Agen', path: '/agen', icon: UserCheck, perm: 'agen.view', cocok: (p) => p === '/agen' || (p.startsWith('/agen/') && !p.startsWith('/agen/komisi')) },
        { name: 'Komisi', path: alamatKomisi, icon: Wallet, permAny: ['agen.payout.approve', 'komisi.view'], cocok: (p) => p === '/komisi' || p.startsWith('/agen/komisi') },
      ],
    },
    {
      name: 'Paket',
      items: [
        { name: 'Paket', path: '/schedules', icon: Package, perm: 'schedule.view' },
        { name: 'Manasik', path: '/manasik', icon: BookOpen, perm: 'manasik.view' },
        { name: 'Kategori', path: '/categories', icon: FolderTree, perm: 'masterdata.view' },
        { name: 'Hotel', path: '/hotels', icon: Hotel, perm: 'masterdata.view' },
        { name: 'Maskapai & Bandara', path: '/airlines', icon: Plane, perm: 'masterdata.view' },
        { name: 'Itinerary', path: '/itineraries', icon: MapPin, perm: 'masterdata.view' },
        { name: 'Benefit Paket', path: '/benefits', icon: Sparkles, perm: 'masterdata.view' },
      ],
    },
    {
      // Produk selain paket umroh (visa, badal, city tour, dst).
      name: 'Layanan',
      items: [
        { name: 'Layanan', path: '/layanan', icon: ShoppingBag, perm: 'layanan.manage' },
        { name: 'Pesanan Layanan', path: '/pesanan-layanan', icon: ReceiptText, perm: 'layanan.manage' },
      ],
    },
    {
      name: 'Inventory',
      items: [
        { name: 'Perlengkapan', path: '/inventory/perlengkapan', icon: Boxes, perm: 'perlengkapan.view' },
        { name: 'Pengajuan Perlengkapan', path: '/inventory/pengajuan', icon: PackageCheck, perm: 'perlengkapan.view' },
        { name: 'Riwayat Stok', path: '/inventory/riwayat-stok', icon: History, perm: 'perlengkapan.view' },
      ],
    },
    {
      // Pesan dari travel ke akun pelanggan (tampil di web publik), bukan data jamaah atau booking.
      name: 'Komunikasi',
      items: [
        { name: 'Pengumuman', path: '/pengumuman', icon: Megaphone, perm: 'pengumuman.manage' },
        { name: 'Banner Promosi', path: '/banner-promosi', icon: GalleryHorizontal, perm: 'banner.manage' },
        { name: 'Landing Page', path: '/landing-page', icon: PanelTop, perm: 'landingpage.manage' },
        { name: 'Jelajah Haramain', path: '/haramain', icon: Landmark, perm: 'haramain.manage' },
      ],
    },
    {
      name: 'Administrasi',
      items: [
        { name: 'Brand', path: '/brands', icon: Building2, perm: 'brand.edit' },
        { name: 'Pengguna', path: '/users', icon: UserCog, perm: 'user.admin' },
      ],
    },
  ];

  const menuGroups = useMemo(
    () => allGroups
      .map((g) => ({ ...g, items: g.items.filter((i) => (!i.holdingOnly || isHolding) && (!i.perm || hasPermission(i.perm)) && (!i.permAny || i.permAny.some(hasPermission))) }))
      .filter((g) => g.items.length > 0),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [hasPermission, isHolding],
  );

  return (
    <>
      {isOpen && (
        <div 
          className="md:hidden fixed inset-0 bg-neutral-900/60 backdrop-blur-sm z-40 transition-opacity"
          onClick={closeDrawer}
        />
      )}

      <aside className={`w-56 bg-sidebar-bg text-neutral-600 h-screen flex flex-col fixed left-0 top-0 border-r border-sidebar-border z-50 transition-transform duration-300 ease-in-out select-none ${isOpen ? 'translate-x-0' : '-translate-x-full md:translate-x-0'}`}>
        {/* Brand Header */}
        <div className="px-5 h-16 border-b border-sidebar-border shrink-0 flex items-center justify-between">
          <div className="flex items-center gap-3">
            {brandIconSrc ? (
              <img
                src={brandIconSrc}
                alt={brandInfo?.name || ''}
                onError={() => setBrandIconFailed(true)}
                className="w-9 h-9 rounded-xl object-contain bg-white border border-neutral-200"
              />
            ) : (
              <div className="w-9 h-9 rounded-xl bg-accent-500 flex items-center justify-center text-white">
                <KaabaIcon className="w-5 h-5" />
              </div>
            )}
            <div>
              <h1 className="text-base font-heading font-semibold text-neutral-900 tracking-tight leading-none truncate max-w-36">
                {isHolding ? 'Azhan Corp' : (brandInfo?.name || 'Azhan Corp')}
              </h1>
              <p className="text-xs font-body text-sidebar-muted mt-1 font-medium">Office Dashboard</p>
            </div>
          </div>
        </div>
        
        {/* Nav Links */}
        <nav className="flex-1 py-4 px-3 space-y-4 overflow-y-auto font-body scrollbar-dark">
          {/* Dashboard Item */}
          <div>
            <NavLink
              to="/"
              end
              onClick={closeDrawer}
              className={({ isActive }) =>
                `flex items-center gap-3 px-3 py-2 text-sm transition-colors duration-100 rounded-md ${
                  isActive
                    ? 'bg-sidebar-active text-sidebar-activeText font-medium'
                    : 'text-sidebar-muted hover:text-neutral-900 hover:bg-sidebar-hover font-normal'
                }`
              }
            >
              <LayoutDashboard className="w-4 h-4 shrink-0" />
              <span>Dashboard</span>
            </NavLink>
          </div>

          {/* Menu Groups — label seksi statis ala SmartHR; semua item terlihat */}
          {menuGroups.map((group) => {
            return (
              <div key={group.name} className="space-y-0.5">
                <div className="px-3 pt-3 pb-1 text-sm text-sidebar-label">
                  {group.name}
                </div>

                {(
                  <div className="space-y-0.5">
                    {group.items.map((item) => {
                      const Icon = item.icon;
                      const isInactive = item.status === 'inactive';
                      
                      return (
                        <NavLink
                          key={item.path}
                          to={item.path}
                          onClick={closeDrawer}
                          className={({ isActive: matched }) => {
                            // Item induk (mis. /jamaah) tidak aktif bila item yang lebih spesifik
                            // (mis. /jamaah/duplikat) sedang dibuka.
                            const isActive = (item.cocok ? item.cocok(location.pathname) : matched) && !menuGroups.some((g) => g.items.some((o) =>
                              o.path !== item.path && o.path.startsWith(`${item.path}/`)
                              && (location.pathname === o.path || location.pathname.startsWith(`${o.path}/`))));
                            if (isInactive) {
                              return 'flex items-center justify-between px-3 py-1.5 text-sm transition-colors rounded-md text-neutral-500 hover:bg-sidebar-surface/50 hover:text-neutral-400 font-medium';
                            }
                            
                            return `flex items-center justify-between px-3 py-2 text-sm transition-colors duration-100 rounded-md ${
                              isActive
                                ? 'bg-sidebar-active text-sidebar-activeText font-medium'
                                : 'text-sidebar-muted hover:text-neutral-900 hover:bg-sidebar-hover font-normal'
                            }`;
                          }}
                        >
                          <div className="flex items-center gap-3 truncate">
                            {Icon && <Icon className="w-4 h-4 shrink-0" />}
                            <span className="truncate">{item.name}</span>
                          </div>
                          {penanda[item.path]?.jumlah > 0 && (
                            <span className="text-xs bg-warning-50 text-warning-800 border border-warning-200 px-1.5 py-0.5 rounded-sm font-medium tabular-nums" title={penanda[item.path].keterangan} aria-label={`${penanda[item.path].jumlah} ${penanda[item.path].keterangan}`}>{penanda[item.path].jumlah}</span>
                          )}
                          {isInactive && (
                            <span className="text-xs bg-neutral-100 text-neutral-400 px-1.5 py-0.5 rounded font-mono">
                              Soon
                            </span>
                          )}
                        </NavLink>
                      );
                    })}
                  </div>
                )}
              </div>
            );
          })}
        </nav>
      </aside>
    </>
  );
};

export default Sidebar;
