const $ = (id) => document.getElementById(id);
const goApp = () => window.go.main.App;

let state = null;
let currentView = 'surucu';
let loginTab = 'qr';
let qrRequested = false;
let wizStep = 1;
let forceApiEdit = false;
let settingsDirty = false;
let encDirty = false;
let lastLang = '';
let lastLogsText = '';

const I18N = {
  tr: {
    subtitle: 'AES-256 Şifreli Disk',
    navDrive: 'Sürücü',
    navEnc: 'Şifreleme (AES-256)',
    navSettings: 'Ayarlar',
    navLogs: 'Kayıtlar',
    footerMeta: 'Sıfır Telemetri · DPAPI + AES-256',
    wizTitle: 'Kurulum Sihirbazı',
    wizSub: '4 kısa adımda Telegram hesabınızı şifreli Windows sanal diskine dönüştürün.',
    st1: 'API Anahtarı', st2: 'Telegram Girişi', st3: 'Şifreleme', st4: 'Sürücüyü Bağla',
    connectingTitle: 'Telegram\'a bağlanılıyor...',
    connectingHint: 'Kayıtlı oturumunuz doğrulanıyor, lütfen bekleyin.',
    wiz1Title: 'Adım 1 / 4 — Telegram API Anahtarı',
    wiz1L1: 'Aşağıdaki butona tıklayıp <b>my.telegram.org</b> sitesini açın, telefon numaranızı (<code>+90...</code>) girin ve Telegram uygulamanıza gelen onay kodunu yazarak giriş yapın.',
    wiz1L2: 'Açılan sayfada <b>sol üstteki "API development tools"</b> bağlantısına tıklayın.',
    wiz1L3: 'Yeni uygulama formunda <b>App title</b>: <code>TeleDisk</code>, <b>Short name</b>: <code>teledisk</code> yazın, Platform olarak <b>Desktop</b> seçip <b>Create application</b> butonuna basın.',
    wiz1L4: 'Açılan ekranda en üstte görünen <b>App api_id</b> (rakam) ve <b>App api_hash</b> (32 karakter) bilgilerini kopyalayıp aşağıya yapıştırın.',
    openMyTg: 'my.telegram.org Sitesini Aç ↗',
    apiIdLbl: 'App API ID (Sadece rakam)',
    apiHashLbl: 'App API Hash (32 karakter)',
    wiz1Next: 'Kaydet ve 2. Adıma Geç →',
    tabQr: 'QR Kod ile Giriş (Önerilen)',
    tabTel: 'Telefon Numarası',
    qrLoading: 'QR kod hazırlanıyor...',
    wiz2QrTitle: 'Adım 2 / 4 — QR Kodu Okutun',
    wiz2Qr1: 'Telefonunuzda <b>Telegram</b> uygulamasını açın.',
    wiz2Qr2: '<b>Ayarlar → Cihazlar → Masaüstü Cihaz Bağla</b> yolunu izleyin.',
    wiz2Qr3: 'Kamerayı soldaki QR koda okutun; otomatik 3. adıma geçilir.',
    backApi: '← API Bilgilerini Değiştir',
    wiz2TelTitle: 'Adım 2 / 4 — Telefon Numarası',
    phoneLbl: 'Ülke kodu ile telefon numaranız',
    sendCode: 'Doğrulama Kodu Gönder',
    back: '← Geri',
    codeTitle: 'Doğrulama Kodu',
    codeHint: 'Telegram uygulamanıza gelen kodu girin.',
    codeLbl: 'Kod',
    signIn: 'Giriş Yap',
    passTitle: 'İki Adımlı Doğrulama',
    passHint: 'Telegram hesabınızın bulut şifresini girin.',
    passLbl: 'Bulut Şifresi',
    confirm: 'Onayla ve Devam Et →',
    wiz3Title: 'Adım 3 / 4 — Dosya Şifreleme (AES-256)',
    wiz3Hint: 'Dosyalarınızın Telegram\'a gönderilmeden önce bilgisayarınızda şifrelenmesini ister misiniz?',
    encOnTitle: '🔒 Evet, AES-256 ile Şifrele (Önerilen)',
    encOnDesc: 'Dosya içeriği ve adları gizlenir. Hızı düşürmez; telefondan Telegram uygulamasıyla doğrudan açılamaz.',
    encOffTitle: '🔓 Hayır, Şifresiz Kullan',
    encOffDesc: 'Dosyalar Telegram kanalında açık durur; telefondan da doğrudan açabilirsiniz.',
    encPass1: 'Ana Parola (en az 6 karakter)',
    encPass2: 'Parolayı Tekrar Girin',
    encWarn: 'Bu parolayı unutursanız şifreli dosyalarınızı geri açamazsınız. Güvenli bir yere not alın.',
    wiz3Next: 'Kaydet ve 4. Adıma Geç →',
    wiz4Title: 'Adım 4 / 4 — Bileşenler ve Sürücü Bağlama',
    compAlert: '<b>Tam Mod Bileşenleri (rclone + WinFsp):</b> 50 MB dosya sınırını kaldırmak için tek tıkla resmi kaynaklarından indirip kurabilirsiniz.',
    prepareBtn: 'Otomatik Hazırla',
    compOk: '✓ rclone ve WinFsp hazır — sınırsız dosya boyutu destekleniyor.',
    letterLbl: 'Sürücü Harfi',
    channelLbl: 'Depo Kanalı',
    wizFinish: 'Kurulumu Tamamla ve Sürücüyü Bağla ✓',
    mountBtn: 'Sürücüyü Bağla',
    openDrive: 'Gezgin\'de Aç',
    unmountBtn: 'Bağlantıyı Kes',
    statFiles: 'Dosya', statEnc: 'Şifreli', statDirs: 'Klasör', statBytes: 'Telegram\'da',
    transfersTitle: 'Sürücü (T:) Aktif Transferleri',
    noTransfers: 'Sürücü (T:) üzerinden aktif transfer yok.',
    directTitle: 'Doğrudan Yükle (0 MB Yerel Disk Kullanımı)',
    directHint: 'Büyük klasörleri (10 GB+) buradan yüklerseniz yerel diskinizden 0 MB alan harcar ve yükleme sürerken T: sürücüsüne girip dosyalarınızı sorunsuz gezebilirsiniz. Windows Gezgini\'nden kopyala–yapıştır davranışını Ayarlar → Yazma Modu bölümünden (Akış / Hızlı) değiştirebilirsiniz.',
    directFilesBtn: 'Dosya Seç ve Yükle',
    directFolderBtn: 'Klasör Seç ve Yükle',
    cancelBtn: 'İptal Et',
    encPageSub: 'Dosyalar bilgisayarınızdan çıkmadan önce AES-256-CTR ile şifrelenir; indeks yedeği AES-256-GCM ile korunur.',
    encCheck: 'Yeni yüklenen tüm dosyaları ve indeks yedeğini AES-256 ile şifrele',
    save: 'Kaydet',
    autoMountLbl: 'Uygulama açıldığında sürücüyü otomatik bağla',
    autoStartLbl: 'Bilgisayar açıldığında TeleDisk\'i otomatik başlat',
    closeNote: 'Not: Pencereyi kapattığınızda TeleDisk sistem tepsisine küçülür ve disk bağlı kalır. Tamamen kapatmak için sistem tepsisindeki simgeden Çıkış deyin (kapalıyken disk görünmez).',
    cacheModeLbl: 'Yazma / Önbellek Modu (Gezgin Kopyala–Yapıştır İçin)',
    modeMinimal: 'Akış Modu (minimal) — 0 MB kuyruk, düşük disk alanı için',
    modeWrites: 'Hızlı Arka Plan Modu (writes) — T: kilitlenmez, biten dosya 5–10 sn\'de silinir',
    cacheModeHint: '<b>Hangisini seçmeli?</b> Tek diskiniz (C:) varsa veya boş alanınız azsa <b>Akış Modu</b>\'nu kullanın (kopyalama sırasında T: bekleyebilir; büyük klasörler için <i>Klasör Seç ve Yükle</i> önerilir). Boş alanı fazla olan bir diskiniz varsa <b>Hızlı Mod</b>\'u seçin; Gezgin\'den kopyalarken bile T: hiç kilitlenmez. Değişiklik sonrası sürücüyü ayırıp tekrar bağlayın.',
    cacheLbl: 'Yerel Önbellek Limiti (GB)',
    cacheDirLbl: 'Önbellek Klasörü (boş alanı fazla olan disk önerilir)',
    pickFolder: 'Klasör Seç',
    clearCache: 'Önbelleği Temizle',
    checkUpdate: 'Güncellemeleri Denetle',
    downloadUpdate: 'İndir ↗',
    versionLbl: 'Sürüm',
    backupBtn: 'İndeksi Yedekle',
    dataDirBtn: 'Veri Klasörünü Aç',
    logoutBtn: 'Hesaptan Çıkış Yap',
  },
  en: {
    subtitle: 'AES-256 Encrypted Disk',
    navDrive: 'Drive',
    navEnc: 'Encryption (AES-256)',
    navSettings: 'Settings',
    navLogs: 'Logs',
    footerMeta: 'Zero Telemetry · DPAPI + AES-256',
    wizTitle: 'Setup Wizard',
    wizSub: 'Turn your Telegram account into an encrypted Windows virtual drive in 4 quick steps.',
    st1: 'API Key', st2: 'Telegram Login', st3: 'Encryption', st4: 'Mount Drive',
    connectingTitle: 'Connecting to Telegram...',
    connectingHint: 'Verifying your saved session, please wait.',
    wiz1Title: 'Step 1 / 4 — Telegram API Key',
    wiz1L1: 'Click the button below to open <b>my.telegram.org</b>, enter your phone number (e.g. <code>+1...</code>), and sign in with the confirmation code sent to your Telegram app.',
    wiz1L2: 'On the next page, click <b>"API development tools"</b> located at the top-left.',
    wiz1L3: 'Fill out the form with <b>App title</b>: <code>TeleDisk</code>, <b>Short name</b>: <code>teledisk</code>, choose <b>Desktop</b> as Platform, and click <b>Create application</b>.',
    wiz1L4: 'Copy the <b>App api_id</b> (numbers) and <b>App api_hash</b> (32 hex characters) shown at the top and paste them below.',
    openMyTg: 'Open my.telegram.org ↗',
    apiIdLbl: 'App API ID (Numbers only)',
    apiHashLbl: 'App API Hash (32 hex chars)',
    wiz1Next: 'Save & Continue to Step 2 →',
    tabQr: 'QR Code Login (Recommended)',
    tabTel: 'Phone Number',
    qrLoading: 'Generating QR code...',
    wiz2QrTitle: 'Step 2 / 4 — Scan QR Code',
    wiz2Qr1: 'Open <b>Telegram</b> on your phone.',
    wiz2Qr2: 'Go to <b>Settings → Devices → Link Desktop Device</b>.',
    wiz2Qr3: 'Scan the QR code on the left; you will advance to Step 3 automatically.',
    backApi: '← Change API Keys',
    wiz2TelTitle: 'Step 2 / 4 — Phone Number',
    phoneLbl: 'Phone number with country code',
    sendCode: 'Send Verification Code',
    back: '← Back',
    codeTitle: 'Verification Code',
    codeHint: 'Enter the code sent to your Telegram app.',
    codeLbl: 'Code',
    signIn: 'Sign In',
    passTitle: 'Two-Step Verification',
    passHint: 'Enter your Telegram cloud password.',
    passLbl: 'Cloud Password',
    confirm: 'Confirm & Continue →',
    wiz3Title: 'Step 3 / 4 — File Encryption (AES-256)',
    wiz3Hint: 'Encrypt files locally on your PC before uploading to Telegram?',
    encOnTitle: '🔒 Yes, Encrypt with AES-256 (Recommended)',
    encOnDesc: 'File contents and names stay private. No speed loss; files can only be opened via TeleDisk.',
    encOffTitle: '🔓 No, Store Unencrypted',
    encOffDesc: 'Files stay readable directly inside the Telegram app on your phone.',
    encPass1: 'Master Passphrase (min 6 chars)',
    encPass2: 'Confirm Passphrase',
    encWarn: 'If you forget this passphrase, encrypted files cannot be recovered. Store it safely.',
    wiz3Next: 'Save & Continue to Step 4 →',
    wiz4Title: 'Step 4 / 4 — Components & Mount Drive',
    compAlert: '<b>Full Mode Components (rclone + WinFsp):</b> Click once to download and install from official sources to remove the 50 MB limit.',
    prepareBtn: 'Auto-Install Components',
    compOk: '✓ rclone & WinFsp ready — unlimited file sizes supported.',
    letterLbl: 'Drive Letter',
    channelLbl: 'Storage Channel',
    wizFinish: 'Finish Setup & Mount Drive ✓',
    mountBtn: 'Mount Drive',
    openDrive: 'Open in Explorer',
    unmountBtn: 'Unmount',
    statFiles: 'Files', statEnc: 'Encrypted', statDirs: 'Folders', statBytes: 'On Telegram',
    transfersTitle: 'Drive (T:) Active Transfers',
    noTransfers: 'No active transfers on Drive (T:).',
    directTitle: 'Direct Upload (0 MB Local Disk Usage)',
    directHint: 'Upload large folders (10 GB+) here with 0 MB local disk usage while keeping T: completely unlocked and browsable. You can switch Windows Explorer copy/paste behavior (Stream vs Fast Mode) in Settings → Write Mode.',
    directFilesBtn: 'Select Files & Upload',
    directFolderBtn: 'Select Folder & Upload',
    cancelBtn: 'Cancel',
    encPageSub: 'Files are encrypted with AES-256-CTR before leaving your PC; index backups use AES-256-GCM.',
    encCheck: 'Encrypt all new uploads and index backups with AES-256',
    save: 'Save',
    autoMountLbl: 'Auto-mount drive on startup',
    autoStartLbl: 'Start TeleDisk automatically with Windows',
    closeNote: 'Note: Closing the window minimizes TeleDisk to the system tray so your drive stays mounted. To fully exit, right-click the tray icon and choose Quit (the drive is hidden while exited).',
    cacheModeLbl: 'Write / Cache Mode (for Explorer Copy–Paste)',
    modeMinimal: 'Stream Mode (minimal) — 0 MB queue, best for low disk space',
    modeWrites: 'Fast Background Mode (writes) — T: stays unlocked, purges in 5–10s',
    cacheModeHint: '<b>Which one to choose?</b> Use <b>Stream Mode</b> if you have limited free space on C: (T: may wait while Explorer streams; use <i>Select Folder &amp; Upload</i> for huge folders). Choose <b>Fast Mode</b> if your cache drive has plenty of free space so T: stays instant and browsable even during Explorer copies. Unmount &amp; remount to apply changes.',
    cacheLbl: 'Local Cache Limit (GB)',
    cacheDirLbl: 'Cache Folder (pick a drive with plenty of free space)',
    pickFolder: 'Browse',
    clearCache: 'Clear Cache',
    checkUpdate: 'Check for Updates',
    downloadUpdate: 'Download ↗',
    versionLbl: 'Version',
    backupBtn: 'Backup Index Now',
    dataDirBtn: 'Open Data Folder',
    logoutBtn: 'Sign Out',
  },
};

function applyLang(lang) {
  lastLang = lang;
  const dict = I18N[lang] || I18N.tr;
  document.documentElement.lang = lang;
  document.querySelectorAll('[data-i18n]').forEach((el) => {
    const k = el.getAttribute('data-i18n');
    if (dict[k]) el.textContent = dict[k];
  });
  document.querySelectorAll('[data-i18n-html]').forEach((el) => {
    const k = el.getAttribute('data-i18n-html');
    if (dict[k]) el.innerHTML = dict[k];
  });
  document.querySelectorAll('.lang-btn').forEach((b) => b.classList.toggle('active', b.dataset.lang === lang));
}

const fmtBytes = (b) => {
  if (!b) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  const i = Math.min(Math.floor(Math.log(b) / Math.log(1024)), u.length - 1);
  return (b / 1024 ** i).toFixed(i ? 1 : 0) + ' ' + u[i];
};

function toast(msg, isError) {
  const el = $('toast');
  el.textContent = msg;
  el.className = 'toast' + (isError ? ' error' : '');
  clearTimeout(toast._t);
  toast._t = setTimeout(() => el.classList.add('hidden'), isError ? 6000 : 3500);
}

async function run(btn, fn) {
  if (btn) btn.disabled = true;
  try {
    return await fn();
  } catch (e) {
    toast(String(e && e.message ? e.message : e), true);
    return null;
  } finally {
    if (btn) btn.disabled = false;
  }
}

function showView(id) {
  for (const s of document.querySelectorAll('.view')) s.classList.toggle('hidden', s.id !== id);
}

function populateLetters(sel, s) {
  const m = s.mounted;
  const letters = [...new Set([...(m ? [m.letter] : []), ...(s.freeLetters || [])])].sort();
  const cur = m ? m.letter : (sel.value || s.letter);
  if (sel.dataset.list !== letters.join()) {
    sel.innerHTML = letters.map((L) => `<option value="${L}">${L}:</option>`).join('');
    sel.dataset.list = letters.join();
  }
  sel.value = letters.includes(cur) ? cur : (letters.includes(s.letter) ? s.letter : letters[letters.length - 1] || 'T');
}

function render(s) {
  state = s;
  const nextLang = s.lang || 'tr';
  if (nextLang !== lastLang) applyLang(nextLang);
  const loggedIn = s.status === 'bagli' || s.status === 'baglandi';
  const showDashboard = loggedIn && s.wizardDone;

  $('navMenu').classList.toggle('hidden', !showDashboard);
  $('userBox').innerHTML = s.user ? '<b></b>' : '';
  if (s.user) $('userBox').querySelector('b').textContent = s.user.name || s.user.phone;
  if (s.version) {
    const v = `v${s.version}`;
    $('appVer').textContent = v;
    $('footerVer').textContent = `TeleDisk ${v}`;
    $('settingsVer').textContent = v;
  }

  const upd = s.update;
  const hasUpd = !!(upd && upd.available);
  $('updateBanner').classList.toggle('hidden', !hasUpd);
  if (hasUpd) {
    $('updateText').textContent = s.lang === 'en'
      ? `New version available: ${upd.latest} (current: ${upd.current})`
      : `Yeni sürüm mevcut: ${upd.latest} (mevcut: ${upd.current})`;
  }

  if (!showDashboard) {
    showView('viewWizard');
    const connecting = s.status === 'baglaniyor';
    if (!s.hasApi || forceApiEdit) wizStep = 1;
    else if (!loggedIn) wizStep = 2;
    else if (wizStep < 3) wizStep = 3;

    $('wizConnecting').classList.toggle('hidden', !connecting);
    $('wizStep1').classList.toggle('hidden', connecting || wizStep !== 1);
    $('wizStep2').classList.toggle('hidden', connecting || wizStep !== 2);
    $('wizStep3').classList.toggle('hidden', connecting || wizStep !== 3);
    $('wizStep4').classList.toggle('hidden', connecting || wizStep !== 4);

    document.querySelectorAll('.step-pill').forEach((p) => {
      const n = Number(p.dataset.step);
      p.classList.toggle('active', n === wizStep);
      p.classList.toggle('done', n < wizStep);
    });

    if (s.apiId && !$('inpApiId').value) $('inpApiId').value = s.apiId;

    if (wizStep === 2 && !connecting) {
      const idle = s.status === 'bagli-degil' || s.status === 'qr-bekleniyor';
      $('stepQr').classList.toggle('hidden', !(idle && loginTab === 'qr'));
      $('stepTel').classList.toggle('hidden', !(idle && loginTab === 'tel'));
      $('stepCode').classList.toggle('hidden', s.status !== 'kod-bekleniyor');
      $('stepPass').classList.toggle('hidden', s.status !== 'sifre-bekleniyor');

      if (s.qr && s.qr.dataUrl) {
        $('qrImg').src = s.qr.dataUrl;
        $('qrLoading').classList.add('hidden');
      } else {
        $('qrImg').removeAttribute('src');
        $('qrLoading').classList.remove('hidden');
      }

      if (s.hasApi && loginTab === 'qr' && s.status === 'bagli-degil' && !qrRequested) {
        qrRequested = true;
        goApp().StartQR().catch((e) => toast(String(e), true));
      }
      if (s.status === 'qr-bekleniyor') qrRequested = true;
    } else {
      qrRequested = false;
    }

    if (wizStep === 4) {
      const ready = s.winfsp && s.hasRclone;
      $('wizCompAlert').classList.toggle('hidden', ready);
      $('wizCompOk').classList.toggle('hidden', !ready);
      if (s.channel) $('wizChannel').value = s.channel;
      populateLetters($('wizLetter'), s);
    }
    return;
  }

  const map = { surucu: 'viewSurucu', sifreleme: 'viewSifreleme', ayarlar: 'viewAyarlar', kayitlar: 'viewKayitlar' };
  showView(map[currentView] || 'viewSurucu');

  const m = s.mounted;
  $('driveCard').classList.toggle('mounted', !!m);
  $('driveTitle').textContent = m ? `TeleDisk (${m.letter}:)` : 'TeleDisk';
  $('driveSub').textContent = m
    ? (s.lang === 'en' ? 'Mounted — open in File Explorer like a local disk.' : 'Bağlı — Windows Gezgini üzerinden normal disk gibi kullanabilirsiniz.')
    : (s.lang === 'en' ? 'Ready to mount' : 'Bağlanmaya hazır');
  $('btnBagla').classList.toggle('hidden', !!m);
  $('btnSurucuAc').classList.toggle('hidden', !m);
  $('btnAyir').classList.toggle('hidden', !m);
  $('selLetter').disabled = !!m;
  populateLetters($('selLetter'), s);

  const encOn = s.encryption && s.encryption.enabled;
  $('badgeEnc').textContent = encOn ? '🔒 AES-256' : (s.lang === 'en' ? '🔓 Unencrypted' : '🔓 Şifresiz');
  $('badgeEnc').classList.toggle('ok', !!encOn);
  $('encStatusText').textContent = encOn
    ? (s.lang === 'en'
      ? `Status: ACTIVE — New uploads and index backups are encrypted with AES-256 (${s.stats?.encrypted || 0} encrypted files).`
      : `Durum: AKTİF — Yeni yüklenen dosyalar ve indeks yedeği AES-256 ile şifreleniyor (${s.stats?.encrypted || 0} şifreli dosya).`)
    : (s.lang === 'en'
      ? 'Status: Off — New files are uploaded to Telegram without encryption.'
      : 'Durum: Kapalı — Yeni dosyalar Telegram\'a şifresiz gönderiliyor.');
  $('badgeMode').textContent = m
    ? (m.mode === 'rclone' ? `WinFsp + rclone (${m.cacheMode || s.cacheMode || 'minimal'})` : 'WebDAV (50 MB)')
    : '—';
  $('stFiles').textContent = (s.stats?.files || 0).toLocaleString();
  $('stEnc').textContent = (s.stats?.encrypted || 0).toLocaleString();
  $('stDirs').textContent = (s.stats?.dirs || 0).toLocaleString();
  $('stBytes').textContent = fmtBytes(s.stats?.bytes || 0);
  $('alertComp').classList.toggle('hidden', !!(s.winfsp && s.hasRclone));
  if (s.channel) $('chTitle').textContent = s.channel;

  if (!encDirty) $('chkEncEnabled').checked = !!encOn;
  if (!settingsDirty) {
    $('optAutoMount').checked = !!s.autoMount;
    $('optAutoStart').checked = !!s.autoStart;
    $('optCacheMode').value = s.cacheMode || 'minimal';
    $('optCache').value = s.cacheSizeGB || 10;
    $('optCacheDir').value = s.cacheDir || '';
  }

  const du = s.directUpload;
  const duActive = !!(du && du.active);
  $('btnDirectFiles').disabled = duActive;
  $('btnDirectFolder').disabled = duActive;
  $('btnDirectCancel').classList.toggle('hidden', !duActive);
  $('directBox').classList.toggle('hidden', !duActive);
  if (duActive) {
    const pct = du.currentTotal ? Math.min(100, (du.currentDone / du.currentTotal) * 100) : 0;
    $('directLabel').textContent = `${du.doneFiles}/${du.totalFiles} — ${du.currentFile || ''}`;
    $('directBytes').textContent = du.currentTotal ? `${fmtBytes(du.currentDone)} / ${fmtBytes(du.currentTotal)}` : '';
    $('directBar').style.width = pct.toFixed(1) + '%';
  }

  const act = $('activityList');
  const list = s.activity || [];
  if (!list.length) {
    act.innerHTML = `<p class="empty">${(I18N[s.lang] || I18N.tr).noTransfers}</p>`;
  } else {
    act.innerHTML = '';
    for (const a of list) {
      const pct = a.total ? Math.min(100, (a.done / a.total) * 100) : 0;
      const div = document.createElement('div');
      div.className = 'activity-item';
      div.innerHTML = `<div class="activity-row"><span class="a-name"></span><span class="a-size"></span></div><div class="bar"><i style="width:${pct.toFixed(1)}%"></i></div>`;
      div.querySelector('.a-name').textContent = `[${a.type}] ${a.name}`;
      div.querySelector('.a-size').textContent = a.total ? `${fmtBytes(a.done)} / ${fmtBytes(a.total)}` : fmtBytes(a.done);
      act.appendChild(div);
    }
  }

  const logEl = $('logOut');
  const logText = (s.logs || []).join('\n');
  if (logText !== lastLogsText) {
    lastLogsText = logText;
    logEl.textContent = logText;
    logEl.scrollTop = logEl.scrollHeight;
  }
}

// Language switch
document.querySelectorAll('.lang-btn').forEach((b) => b.addEventListener('click', () => {
  goApp().SetLang(b.dataset.lang);
}));

// Wizard handlers
$('btnOpenMyTg').onclick = () => {
  goApp().OpenURL('https://my.telegram.org');
  toast('my.telegram.org');
};
$('lnkDevSite').onclick = (e) => {
  e.preventDefault();
  goApp().OpenURL('https://www.eroldizdar.tr');
};

$('btnWiz1Next').onclick = async () => {
  const ok = await run($('btnWiz1Next'), () => goApp().SaveAPI($('inpApiId').value, $('inpApiHash').value));
  if (ok !== null) {
    forceApiEdit = false;
    qrRequested = false;
    wizStep = 2;
    if (state) render(await goApp().GetState());
  }
};

$('btnWiz2Back').onclick = $('btnWiz2BackTel').onclick = async () => {
  await goApp().CancelQR();
  forceApiEdit = true;
  wizStep = 1;
  if (state) render(state);
};

document.querySelectorAll('input[name="wizEnc"]').forEach((r) => r.addEventListener('change', () => {
  const on = r.value === 'on' && r.checked;
  $('chEncOn').classList.toggle('active', on);
  $('chEncOff').classList.toggle('active', !on);
  $('wizEncPassBox').classList.toggle('hidden', !on);
}));

$('btnWiz3Next').onclick = async () => {
  const on = document.querySelector('input[name="wizEnc"]:checked').value === 'on';
  if (on) {
    const p1 = $('wizEncPass1').value;
    const p2 = $('wizEncPass2').value;
    if (p1.length < 6) return toast('En az 6 karakterli parola girin / Min 6 chars.', true);
    if (p1 !== p2) return toast('Parolalar eşleşmiyor / Passphrases do not match.', true);
    const ok = await run($('btnWiz3Next'), () => goApp().ConfigureEncryption(true, p1));
    if (ok === null) return;
    $('wizEncPass1').value = '';
    $('wizEncPass2').value = '';
  } else {
    await run($('btnWiz3Next'), () => goApp().ConfigureEncryption(false, ''));
  }
  wizStep = 4;
  render(await goApp().GetState());
};

const prepareHandler = (btn) => async () => {
  toast('rclone + WinFsp hazırlanıyor...');
  const ok = await run(btn, () => goApp().PrepareComponents());
  if (ok !== null) toast('Bileşenler hazır / Components ready!');
};
$('btnWizPrepare').onclick = prepareHandler($('btnWizPrepare'));
$('btnPrepare').onclick = prepareHandler($('btnPrepare'));

$('btnWizFinish').onclick = async () => {
  if (state && (!state.winfsp || !state.hasRclone)) {
    toast('Tam mod bileşenleri (rclone + WinFsp) hazırlanıyor...');
    await run($('btnWizFinish'), () => goApp().PrepareComponents());
  }
  toast('Sürücü bağlanıyor...');
  const l = await run($('btnWizFinish'), () => goApp().Mount($('wizLetter').value));
  if (l) {
    await goApp().FinishWizard();
    await goApp().OpenDrive();
    toast(`${l}: bağlandı!`);
  }
};

// Login tabs
document.querySelectorAll('.tab').forEach((b) => b.addEventListener('click', async () => {
  loginTab = b.dataset.tab;
  document.querySelectorAll('.tab').forEach((x) => x.classList.toggle('active', x === b));
  if (loginTab === 'tel') await goApp().CancelQR();
  else qrRequested = false;
  if (state) render(state);
}));

$('btnKodGonder').onclick = async () => {
  const viaApp = await run($('btnKodGonder'), () => goApp().SendCode($('inpTel').value));
  if (viaApp !== null) toast('Doğrulama kodu gönderildi.');
};
$('btnGeriTel').onclick = async () => {
  loginTab = 'tel';
  await goApp().ResetLogin();
};
$('btnGirisYap').onclick = async () => {
  await run($('btnGirisYap'), () => goApp().SignIn($('inpCode').value));
};
$('btnPassOnayla').onclick = async () => {
  const ok = await run($('btnPassOnayla'), () => goApp().CheckPassword($('inpPass').value));
  $('inpPass').value = '';
  if (ok !== null) toast('Giriş başarılı!');
};

// Dashboard handlers
document.querySelectorAll('.nav').forEach((b) => b.addEventListener('click', () => {
  document.querySelectorAll('.nav').forEach((x) => x.classList.toggle('active', x === b));
  currentView = b.dataset.view;
  if (currentView !== 'ayarlar') settingsDirty = false;
  if (currentView !== 'sifreleme') encDirty = false;
  if (state) render(state);
}));

['optAutoMount', 'optAutoStart', 'optCacheMode', 'optCache', 'optCacheDir'].forEach((id) => {
  const el = $(id);
  if (el) {
    el.addEventListener('change', () => { settingsDirty = true; });
    el.addEventListener('input', () => { settingsDirty = true; });
  }
});
$('chkEncEnabled').addEventListener('change', () => { encDirty = true; });
$('inpEncPass').addEventListener('input', () => {
  if ($('inpEncPass').value.length > 0) {
    $('chkEncEnabled').checked = true;
    encDirty = true;
  }
});

$('btnBagla').onclick = async () => {
  toast('Bağlanıyor...');
  const l = await run($('btnBagla'), () => goApp().Mount($('selLetter').value));
  if (l) toast(`${l}: bağlandı!`);
};
$('btnDirectFiles').onclick = async () => {
  await run($('btnDirectFiles'), () => goApp().UploadFiles(''));
};
$('btnDirectFolder').onclick = async () => {
  await run($('btnDirectFolder'), () => goApp().UploadFolder(''));
};
$('btnDirectCancel').onclick = () => goApp().CancelDirectUpload();
$('btnSurucuAc').onclick = () => goApp().OpenDrive();
$('btnAyir').onclick = () => run($('btnAyir'), () => goApp().Unmount());

$('btnEncSave').onclick = async () => {
  const ok = await run($('btnEncSave'), () => goApp().ConfigureEncryption($('chkEncEnabled').checked, $('inpEncPass').value));
  if (ok !== null) {
    encDirty = false;
    $('inpEncPass').value = '';
    toast('Kaydedildi / Saved.');
  }
};

$('btnUpdateDownload').onclick = () => {
  const url = (state && state.update && state.update.url) || 'https://github.com/edizdar/TeleDisk/releases/latest';
  goApp().OpenURL(url);
};
$('btnPickCache').onclick = async () => {
  const dir = await run($('btnPickCache'), () => goApp().PickCacheDir());
  if (dir) {
    $('optCacheDir').value = dir;
    settingsDirty = true;
  }
};
$('btnClearCache').onclick = async () => {
  const ok = await run($('btnClearCache'), () => goApp().ClearCache());
  if (ok !== null) toast(state?.lang === 'en' ? 'Cache cleared.' : 'Önbellek temizlendi.');
};
$('btnCheckUpdate').onclick = async () => {
  const info = await run($('btnCheckUpdate'), () => goApp().CheckUpdates());
  if (info) {
    if (info.available) toast(state?.lang === 'en' ? `New version: ${info.latest}` : `Yeni sürüm mevcut: ${info.latest}`);
    else toast(state?.lang === 'en' ? `You are up to date (${info.current}).` : `Güncel sürümü kullanıyorsunuz (${info.current}).`);
  }
};
$('btnAyarKaydet').onclick = async () => {
  const cacheGB = Math.max(1, parseInt($('optCache').value, 10) || 10);
  const ok = await run($('btnAyarKaydet'), () => goApp().SaveSettings($('optAutoMount').checked, $('optAutoStart').checked, cacheGB, $('optCacheDir').value, $('optCacheMode').value));
  if (ok !== null) {
    settingsDirty = false;
    toast(state?.lang === 'en' ? 'Settings saved and applied.' : 'Ayarlar kaydedildi ve uygulandı.');
  }
};

$('btnYedekle').onclick = async () => {
  const ok = await run($('btnYedekle'), () => goApp().BackupNow());
  if (ok !== null) toast('Yedeklendi / Backed up.');
};
$('btnVeriAc').onclick = () => goApp().OpenDataDir();
$('btnCikis').onclick = async () => {
  if (!confirm('Hesaptan çıkış yapılsın mı? / Sign out?')) return;
  wizStep = 1;
  await run($('btnCikis'), () => goApp().Logout());
};

// Boot
window.addEventListener('DOMContentLoaded', async () => {
  if (window.runtime && window.runtime.EventsOn) {
    window.runtime.EventsOn('state', (s) => render(s));
  }
  const s = await goApp().GetState();
  if (s) render(s);
});
