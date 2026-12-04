// Status booking: satu sumber label & nada Badge untuk daftar Booking, Detail Booking, dan Detail Akun.
export const BOOKING_STATUS_META = {
  draft: { label: 'Draft', variant: 'warning' },
  baru: { label: 'Baru', variant: 'info' },
  dp: { label: 'DP', variant: 'warning' },
  booking_seat: { label: 'Booking Seat', variant: 'warning' },
  lunas: { label: 'Lunas', variant: 'success' },
  batal: { label: 'Batal', variant: 'danger' },
};

export function getBookingStatusMeta(status) {
  return BOOKING_STATUS_META[status] || { label: status || '-', variant: 'neutral' };
}

// [nada, label] untuk pemanggil lama (pencarian topbar, dashboard brand).
export function getStatusBadgeConfig(status) {
  const { variant, label } = getBookingStatusMeta(status);
  return [variant, label];
}


export function getSeatLockIcon(status, isSeatBlocked) {
  if (status === 'batal' || status === 'draft') return null; // Booking batal & draft tidak menampilkan status seat
  return isSeatBlocked
    ? { icon: 'CircleCheckBig', colorClass: 'text-success-600', label: 'Seat Di-hold' }
    : { icon: 'Loader', colorClass: 'text-warning-600', label: 'Seat Belum Di-hold' };
}

// Status pembayaran: satu sumber label & gaya untuk Detail Booking dan daftar Pembayaran.
// Warna diatur Badge (satu gaya status); di sini cukup label dan nada.
export const PAYMENT_STATUS_META = {
  pending: { label: 'Menunggu', variant: 'warning' },
  confirmed: { label: 'Terkonfirmasi', variant: 'success' },
  rejected: { label: 'Ditolak', variant: 'danger' },
  // void: pembayaran terkonfirmasi yang dibatalkan admin (salah catat); tidak ikut dihitung sebagai dana masuk.
  void: { label: 'Dibatalkan', variant: 'neutral' },
};

export function getPaymentStatusMeta(status) {
  return PAYMENT_STATUS_META[status] || { label: status || '-', variant: 'neutral' };
}
