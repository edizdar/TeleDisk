<p align="center">
  <img src="docs/logo.png" alt="TeleDisk Logo" width="128">
</p>

# TeleDisk — Uçtan Uca AES-256 Şifreli Telegram Sanal Diski / Encrypted Telegram Virtual Drive

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Wails](https://img.shields.io/badge/Wails-v2-DF0000)](https://wails.io/)
[![Platform](https://img.shields.io/badge/Platform-Windows%2010%2F11-0078D6?logo=windows)](https://github.com/edizdar/TeleDisk/releases)

**[🇹🇷 Türkçe](#-türkçe)** | **[🇬🇧 English](#-english)** | **[📚 Wiki](https://github.com/edizdar/TeleDisk/wiki)** | **[📦 Releases](https://github.com/edizdar/TeleDisk/releases)**

---

<p align="center">
  <img src="docs/screenshots/explorer-drive-1pb.png" alt="TeleDisk (T:) — 1,00 PB Windows Gezgini Görünümü">
</p>

<p align="center">
  <img src="docs/screenshots/wizard-step1-api.png" alt="TeleDisk Kurulum Sihirbazı" width="48%">
  <img src="docs/screenshots/dashboard.png" alt="TeleDisk Sürücü Paneli" width="48%">
</p>

---

## 🇹🇷 Türkçe

**TeleDisk**, Telegram hesabınızı Windows üzerinde şifreli bir sanal sabit disk (`T:`, `U:` vb.) olarak kullanmanızı sağlayan, **Go + Wails** ile geliştirilmiş, açık kaynaklı, hafif ve sıfır telemetrili masaüstü uygulamasıdır.

### Öne Çıkan Özellikler
* **Hafif Native Uygulama (Electron Yok):** Windows 10/11'de yerleşik gelen Edge WebView2 motorunu kullanır; Chromium taşımadığı için düşük boyutlu ve çok düşük RAM tüketimlidir.
* **Uçtan Uca AES-256 Şifreleme:**
  * Dosyalar bilgisayarınızdan çıkmadan önce **AES-256-CTR** (scrypt + dosya başına benzersiz HKDF-SHA256 anahtarı) ile şifrelenir.
  * CTR modu sayesinde büyük videolarda ve arşivlerde rastgele erişimli (`Range`) ileri/geri sarma anlık çalışır; donanım hızlandırmalı AES-NI ile hız kaybı yaşanmaz.
  * Şifreleme açıkken dosya adları Telegram'a `td_...enc` olarak anonimleştirilerek gönderilir.
  * Klasör/dosya indeksi Telegram'daki özel kanalınıza **AES-256-GCM** ile bütünlük korumalı ve şifreli olarak yedeklenir.
* **Windows DPAPI Koruması:** Telegram oturumu, API Hash ve şifreleme parolası diske asla düz metin olarak yazılmaz; Windows `CryptProtectData` (DPAPI) ile kullanıcıya özel şifrelenir.
* **Sıfır Sunucu / Sıfır Veritabanı:** PostgreSQL, Docker veya harici sunucu gerekmez; tüm verileriniz kendi özel Telegram kanalınızda (`TeleDisk Depo`) saklanır.
* **Sınırsız Dosya Boyutu & Sıfır Kuyruk Birikimi:** 2 GB üstü dosyaları otomatik 1900 MB parçalara böler. Windows Gezgini'nden kopyala–yapıştır/taşıma yaparken `--webdav-vendor=rclone` + `--vfs-cache-mode=minimal` ile dosyalar **tek tek akışla** yüklenir; tek diskiniz (`C:`) olsa ve az yer kalsa bile 50 GB+ klasör taşırken önbellek birikmez. Ayrıca uygulama içindeki **Doğrudan Dosya / Klasör Yükle** ile 0 MB yerel alan harcayarak toplu yükleme yapabilirsiniz.
* **Otomatik Güncelleme Bildirimi:** Yeni sürüm yayınlandığında uygulama açılışta GitHub üzerinden kontrol ederek tek tıkla bildirim gösterir.
* **Çift Dil (TR / EN) ve Responsive Arayüz:** Uygulama içinden anında Türkçe veya İngilizce geçişi yapılabilir.

---

### Adım Adım Kurulum ve Kullanım

1. **[Releases](https://github.com/edizdar/TeleDisk/releases)** sayfasından `TeleDisk-windows-amd64.exe` dosyasını indirip çalıştırın.
2. **Adım 1 — Telegram API Anahtarı Alma (Tek Seferlik):**
   * Uygulamadaki **my.telegram.org Sitesini Aç ↗** butonuna tıklayın.
   * Telefon numaranızı ülke kodu ile (`+90...`) girin ve Telegram uygulamanıza gelen onay kodunu yazarak giriş yapın.
   * Açılan sayfada **sol üstteki "API development tools"** bağlantısına tıklayın.
   * Yeni uygulama formunda **App title**: `TeleDisk`, **Short name**: `teledisk` yazın, Platform olarak **Desktop** seçip **Create application** butonuna basın.
   * Açılan ekranda en üstte görünen **App api_id** (rakam) ve **App api_hash** (32 karakter) değerlerini kopyalayıp TeleDisk'teki alanlara yapıştırın ve **Kaydet ve 2. Adıma Geç** butonuna basın.
3. **Adım 2 — Telegram Girişi:**
   * **QR Kod ile:** Telefonunuzda Telegram → *Ayarlar → Cihazlar → Masaüstü Cihaz Bağla* yolunu izleyip QR kodu okutun (iki adımlı doğrulama varsa bulut şifrenizi girin).
   * Alternatif olarak **Telefon Numarası** sekmesinden kod ile de giriş yapabilirsiniz.
4. **Adım 3 — AES-256 Şifreleme Seçimi:**
   * **🔒 Evet, AES-256 ile Şifrele (Önerilen):** En az 6 karakterli güçlü bir ana parola belirleyin. *(Parolayı unutursanız şifreli dosyalar kurtarılamaz; güvenli bir yere not alın.)*
   * **🔓 Hayır, Şifresiz Kullan:** Dosyaların telefonunuzdaki Telegram uygulamasından da doğrudan açılmasını istiyorsanız bu seçeneği seçebilirsiniz.
5. **Adım 4 — Bileşenler ve Sürücü Bağlama:**
   * **Kurulumu Tamamla ve Sürücüyü Bağla** butonuna tıklayın. `rclone` veya `WinFsp` eksikse uygulama bunları otomatik olarak resmi kaynaklarından indirip kurar (WinFsp kurulumunda Windows yönetici iznini onaylayın) ve seçtiğiniz sürücüyü (`T:`) Windows Gezgini'nde açar.

> **Önemli Not:** Pencereyi çarpıdan (`X`) kapattığınızda TeleDisk sağ alttaki **sistem tepsisine** küçülür ve sanal diskiniz (`T:`) bağlı kalır. Tamamen kapatmak için sistem tepsisindeki simgeye sağ tıklayıp **Çıkış** deyin (uygulama kapalıyken sanal disk görünmez). Bilgisayar açıldığında otomatik çalışması için **Ayarlar → Bilgisayar açıldığında TeleDisk'i otomatik başlat** seçeneğini açabilirsiniz.

---

### Dosya Yükleme ve Yazma Modları (Hangisini Kullanmalıyım?)

TeleDisk üç farklı kullanım senaryosuna göre optimize edilmiştir:

| Yöntem | Ne Zaman Kullanmalı? | Yerel Disk Kullanımı | Aktarım Sırasında `T:` Erişimi |
| :--- | :--- | :--- | :--- |
| **Doğrudan Dosya / Klasör Yükle** *(Uygulama İçi)* | 10 GB–500 GB arası büyük klasörler / toplu yedekler | **0 MB** (RAM'de şifreleyip doğrudan Telegram'a gönderir, kaldığı yerden devam eder) | **Tamamen açık ve anlık** |
| **Gezgin — Akış Modu (`minimal`)** *(Varsayılan)* | Tek diski (`C:`) olan veya az boş alanı kalan bilgisayarlarda kopyala–yapıştır | **0 MB kuyruk** (dosyaları tek tek akışla gönderir) | Aktif dosya bitene kadar bekleyebilir |
| **Gezgin — Hızlı Mod (`writes`)** *(Ayarlar'dan seçilir)* | Önbellek diskinde (`D:`, `H:` vb.) boş yeri olan bilgisayarlarda günlük kopyala–yapıştır ve tarayıcı indirmeleri | Geçici önbellek kullanır; **biten dosya 5–10 sn içinde otomatik silinir** | **Asla kilitlenmez, anında gezilebilir** |

> **İpucu:** *Ayarlar → Yazma / Önbellek Modu* seçeneğini değiştirdikten sonra **Bağlantıyı Kes → Sürücüyü Bağla** yapmanız yeterlidir.

---

### Yeni Bilgisayara Geçiş / Format Sonrası Kurtarma

Tüm dosyalarınız ve şifreli indeks yedeğiniz (`AES-256-GCM`) yerel diskinizde değil, **Telegram'daki özel `TeleDisk Depo` kanalınızda** tutulur. Yeni bir bilgisayara geçtiğinizde veya Windows'u yeniden kurduğunuzda verileriniz kaybolmaz:

1. Yeni sistemde TeleDisk'i indirip çalıştırın.
2. **Adım 1–2:** `api_id` / `api_hash` bilgilerinizi ve Telegram hesabınızı yeniden doğrulayın (QR kod veya telefon kodu ile).
3. **Adım 3:** Şifreleme kullandıysanız **aynı AES-256 ana parolasını** girin.
4. TeleDisk, `TeleDisk Depo` kanalındaki sabitli en güncel indeks dosyasını otomatik bulup indirir ve tüm klasör/dosya yapınızı geri yükler.

> **Önemli (DPAPI):** `%APPDATA%\TeleDisk\{config.json, index.json}` dosyaları Windows kullanıcı SID'inize bağlı DPAPI anahtarıyla şifrelenir. Bu dosyaları başka bir bilgisayara veya yeni kurulmuş bir Windows'a kopyalayıp yapıştırmak çalışmaz; kurtarma her zaman Telegram hesabınız + AES-256 parolanız üzerinden yapılır.

### Yapılması ve Yapılmaması Gerekenler

**Yapılması Gerekenler:**
* **AES-256 ana parolanızı** güvenli bir parola yöneticisinde saklayın.
* Uygulamayı kaldırmadan, sürüm güncellemeden veya bilgisayarı yeniden başlatmadan önce sistem tepsisindeki simgeye sağ tıklayıp **Çıkış** deyin (`T:` sürücüsü ve `rclone` temizce ayrılır).
* Önbellek (cache) klasörünü **sağlıklı ve hızlı bir SSD/NVMe diske** ayarlayın.

**Yapılmaması Gerekenler:**
* Telegram'daki **`TeleDisk Depo` özel kanalını veya kanal içindeki sabitli indeks mesajını** asla silmeyin.
* **AES-256 parolanızı** kaybetmeyin (uçtan uca şifreleme nedeniyle parolasız kurtarma imkânsızdır).
* TeleDisk çalışırken **`rclone.exe` / `TeleDisk` sürecini zorla sonlandırmayın** (açık `WinFsp` tutamaçları kalabilir).
* TeleDisk kullanırken **`WinFsp`** veya **Microsoft Edge WebView2** bileşenlerini sistemden kaldırmayın.
* Önbellek dizinini arızalı, çok yavaş veya çıkarılabilir bir diske yönlendirmeyin.

### Kaynak Koddan Derleme
```powershell
git clone https://github.com/edizdar/TeleDisk.git
cd TeleDisk
go test -v ./...
wails build -clean -platform windows/amd64 -ldflags "-s -w"
```

---

## 🇬🇧 English

**TeleDisk** is a lightweight, open-source, zero-telemetry Windows desktop application built with **Go + Wails** that turns your Telegram account into an end-to-end **AES-256 encrypted** virtual hard drive (`T:`, `U:`, etc.).

### Key Features
* **Lightweight Native Binary (No Electron):** Uses Windows' built-in Edge WebView2 engine — no bundled Chromium, low memory footprint.
* **End-to-End AES-256 Encryption:**
  * Files are encrypted locally with **AES-256-CTR** (scrypt master key + per-file HKDF-SHA256 keys) before leaving your PC.
  * Supports instant random-access seeking (`Range` requests) for large videos and archives with virtually zero CPU overhead via AES-NI.
  * Filenames are anonymized as `td_...enc` on Telegram when encryption is enabled.
  * Directory index backups pinned in your private Telegram channel are authenticated and encrypted with **AES-256-GCM**.
* **Windows DPAPI Secret Protection:** Telegram session, API Hash, and encryption passphrase are encrypted at rest using Windows `CryptProtectData`.
* **Zero Server / Zero Database:** No PostgreSQL, Docker, or external backend required; everything lives in your private Telegram channel (`TeleDisk Depo`).
* **Unlimited File Size & Zero Cache Backlog:** Automatically splits files over 2 GB into 1900 MB chunks. Windows Explorer copy/paste/move into `T:` streams files **one at a time** via `--webdav-vendor=rclone` + `--vfs-cache-mode=minimal`, so even moving 50 GB+ from a nearly-full single `C:` drive will not build up a multi-GB cache backlog. You can also use **Direct File / Folder Upload** for 0 MB local disk usage.
* **Update Notifications:** Automatically checks GitHub Releases on startup and notifies you when a newer version is available.
* **Bilingual (TR / EN) & Responsive UI:** Instant language switching inside the app.

---

### Step-by-Step Setup Guide

1. Download and run `TeleDisk-windows-amd64.exe` from the **[Releases](https://github.com/edizdar/TeleDisk/releases)** page.
2. **Step 1 — Get Your Telegram API Key (One-time):**
   * Click **Open my.telegram.org ↗** inside TeleDisk.
   * Enter your phone number with country code and sign in with the confirmation code sent to your Telegram app.
   * Click **"API development tools"** at the **top-left** of the page.
   * Fill in **App title**: `TeleDisk`, **Short name**: `teledisk`, select **Desktop** as Platform, and click **Create application**.
   * Copy **App api_id** (numbers) and **App api_hash** (32 hex characters) from the top of the page, paste them into TeleDisk, and click **Save & Continue**.
3. **Step 2 — Sign In to Telegram:**
   * Scan the QR code via Telegram mobile (*Settings → Devices → Link Desktop Device*) or use the **Phone Number** tab (+ 2FA cloud password if enabled).
4. **Step 3 — Choose AES-256 Encryption:**
   * Enable **AES-256 encryption** with a strong passphrase (min. 6 characters) for full privacy, or leave unencrypted if you want to view files directly inside Telegram on mobile.
5. **Step 4 — Auto-Prepare & Mount:**
   * Click **Finish Setup & Mount Drive**. TeleDisk automatically fetches official `rclone` and `WinFsp` if needed (approve the Windows UAC prompt for WinFsp) and opens your mounted drive (`T:`) in File Explorer.

> **Important Note:** Closing the window (`X`) minimizes TeleDisk to the **system tray** so your `T:` drive stays mounted. To fully exit, right-click the tray icon and select **Quit** (the drive is hidden while exited). Enable **Settings → Start TeleDisk automatically with Windows** for automatic startup.

---

### Upload & Write Modes (Which Should I Use?)

TeleDisk supports three workflows depending on your disk space and transfer size:

| Mode | Best For | Local Disk Usage | Browsing `T:` During Transfer |
| :--- | :--- | :--- | :--- |
| **Direct File / Folder Upload** *(In-App)* | Large folders (10 GB–500 GB+) and bulk backups | **0 MB** (streams & encrypts in RAM, supports smart resume) | **Instant & fully unlocked** |
| **Explorer — Stream Mode (`minimal`)** *(Default)* | Copy/paste on single-drive (`C:`) PCs with limited free space | **0 MB backlog** (streams one file at a time) | May wait until current file finishes |
| **Explorer — Fast Mode (`writes`)** *(In Settings)* | Everyday copy/paste & browser downloads when cache drive (`D:`, `H:`, etc.) has free space | Temporary write cache; **auto-purged 5–10s after upload completes** | **Never locks, always instant** |

> **Tip:** After changing *Settings → Write / Cache Mode*, click **Unmount → Mount Drive** to apply the new mode.

---

### Moving to a New PC / Post-Reinstall Recovery

Your files and encrypted directory index backup (`AES-256-GCM`) live in your **private `TeleDisk Depo` Telegram channel**, not only on your local drive. Reinstalling Windows or moving to a new PC does not lose your data:

1. Download and run TeleDisk on the new system.
2. **Steps 1–2:** Re-enter your `api_id` / `api_hash` and sign in to your Telegram account (QR code or phone code).
3. **Step 3:** If encryption was enabled, enter the **exact same AES-256 master passphrase**.
4. TeleDisk automatically fetches the pinned latest index from your `TeleDisk Depo` channel and restores your entire folder and file structure.

> **Important (DPAPI):** Local `%APPDATA%\TeleDisk\{config.json, index.json}` files are encrypted with Windows DPAPI tied to the local Windows user SID. Copying them to a different PC or a fresh Windows install will not work — always recover via your Telegram account + AES-256 passphrase.

### Do's and Don'ts

**Do:**
* Store your **AES-256 master passphrase** safely in a password manager.
* Always quit via the system tray (**Quit**) before updating, uninstalling, or rebooting so `T:` and `rclone` unmount cleanly.
* Keep the cache directory on a **healthy, fast SSD/NVMe drive**.

**Don't:**
* Never delete the **`TeleDisk Depo` private channel** or its pinned index message on Telegram.
* Never lose your **AES-256 passphrase** (end-to-end encryption cannot be recovered without it).
* Do not force-kill **`rclone.exe` / `TeleDisk`** while `T:` is mounted (may leave stale `WinFsp` handles).
* Do not uninstall **`WinFsp`** or **Microsoft Edge WebView2** while using TeleDisk.
* Do not point the cache directory to a failing, slow, or removable disk.

### Build from Source
```powershell
git clone https://github.com/edizdar/TeleDisk.git
cd TeleDisk
go test -v ./...
wails build -clean -platform windows/amd64 -ldflags "-s -w"
```

---

## Geliştirici / Developer

**Erol Dizdar** — [https://www.eroldizdar.tr](https://www.eroldizdar.tr)

## Lisans / License

Bu proje **MIT Lisansı** altında lisanslanmıştır. Detaylar için [LICENSE](LICENSE) dosyasına bakabilirsiniz.  
This project is licensed under the **MIT License** — see the [LICENSE](LICENSE) file for details.
