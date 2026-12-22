[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

# codeagent-router

T3 Code'un bu makinede önbelleğe aldığı ajan kotalarını okur, bir görevi hangi modelin çalıştıracağını planlar ve bu planı sağlayıcının kendi programında yürütebilir.

> 🇬🇧 For English see [README.md](README.md)

---

## Hızlı Başlangıç

```bash
curl -fsSL https://raw.githubusercontent.com/sametbrr/codeagent-router/main/install.sh | sh   # ~/.local/bin içine kurar
codeagent-router status
codeagent-router plan "Tidy the dashboard filters"
```

Tek bir binary'dir; ağ, API anahtarı ve sürekli çalışan servis gerektirmez.

---

## Özellikler

- **Yerel kota okuma** — T3 Code önbelleğindeki Claude, Codex ve Antigravity kayıtlarını okur; hesaplarla hiçbir bağlantı kurmaz.
- **T3 Code olmadan da çalışır** — T3 Code'da bir sağlayıcının kaydı yoksa ama programı (`claude`, `codex`, `agy`) kuruluysa, sağlayıcı en sona planlanır ve kotası bilinmiyor olarak gösterilir. Çok eski ölçülmüş kota da böyledir; ancak son ölçümde bitmiş ve henüz yenilenmemişse bitmiş sayılır.
- **Eski veri kullanılmaz** — 15 dakikadan eski ya da yenilenme zamanı geçmiş kayıt dikkate alınmaz.
- **Ekonomi ve rezerv seviyeleri** — en dar pencerede kalan %30 ve altı ekonomi, %10 ve altı rezerv sayılır.
- **İşin türüne göre plan** — hafif iş hafif modele, rutin iş günlük modele gider. Büyük ve zor işi büyük model yönetir: planlar, işi küçük modellere parçalara böler ve sonucu kontrol eder. Hassas iş her zaman kontrolle biter.
- **Büyük model yönetir, küçük modeller çalışır** — plan adımı en çok 8 parça belirleyip her birini hafif ya da günlük modele verebilir. Parçalar aynı klasörde sırayla çalışır.
- **Ters gidince bir üst kademe** — başarısız olan adımı bir üst model tekrarlar; kontrolün reddettiği işi o düzeltir ve kontrol bir kez daha yapılır.
- **Geçmiş görevlerden öğrenir** — görevleri sık sık daha güçlü model gerektiren sınıf bir üst kademeye çıkar; kontrolleri hep onaylanan büyük işte kontrol atlanır.
- **Kota hızını izler** — haftalık kota bolsa büyük ve zor işi en güçlü model kontrol eder; azaldığında rutin iş hafif modele geçer.
- **Tercihleriniz tek dosyada** — sağlayıcı sırası, eforlar ve yukarıdaki davranışların her biri programa dokunmadan `prefs set` ile değişir.
- **Ajan skill'i** — `skills/codeagent-router`, bir ajanın aynı kurallarla görev planlamasını ya da dağıtmasını sağlar.
- **Planı yürütür** — `run`, her adımı planlanan model ve eforla `claude`, `codex` ya da `agy` içinde başlatır; `--write` verilmedikçe salt okunurdur ve neyin istendiğini, sağlayıcının neyi bildirdiğini kaydeder.
- **API anahtarı değil abonelik** — API anahtarı değişkenleri adımlardan çıkarılır ve kayıtta listelenir.
- **Yedek sağlayıcı ve devam** — `--fallback` ile kota bitince adım sıradaki sağlayıcıya geçer; biten adımlar iki kez çalışmaz, yarıda kesilen yazma adımı `--retry-uncertain` olmadan tekrarlanmaz.
- **Model kataloğu** — her kademenin modeli, kontrolden geçen bir aday üzerinden değiştirilir ve geri alınabilir; `catalog suggest`, daha yeni bir model listelendiğinde geçişi hazırlar.
- **`status` ve `plan` hiçbir şey saklamaz** — yalnızca `run` kayıt tutar; kayıt görev metnini içerir ve `~/.codeagent-router/tasks` altındadır.

---

## Gereksinimler

- `install.sh` için macOS ya da Linux. Windows'ta PowerShell'de `irm https://raw.githubusercontent.com/sametbrr/codeagent-router/main/install.ps1 | iex` çalıştır; Windows makinede henüz denenmedi
- Go 1.26 veya üstü yalnızca kaynaktan derlemek için gerekir (yalnızca standart kütüphane)
- Kota değerleri için T3 Code. O olmadan da plan çalışır, kotalar bilinmiyor görünür

---

## Kurulum

```bash
curl -fsSL https://raw.githubusercontent.com/sametbrr/codeagent-router/main/install.sh | sh
codeagent-router install-skill ~/.agents/skills    # binary içindeki skill'i yazar
```

Betik, sistemine uygun binary'yi son [sürümden](https://github.com/sametbrr/codeagent-router/releases) indirir, sürümün sağlama toplamlarıyla doğrular ve `~/.local/bin` içine koyar. Güncellemek için yeniden çalıştır. Belirli bir sürüm için `VERSION=0.1.0` ayarla. Windows binary'leri sürümler sayfasında.

Kaynaktan derlemek için:

```bash
git clone https://github.com/sametbrr/codeagent-router && cd codeagent-router
make install          # codeagent-router komutunu ~/.local/bin içine kurar
make install-skill    # skill'i ~/.agents/skills ve ~/.claude/skills altına bağlar
```

Binary'yi başka bir yere kurmak için `INSTALL_DIR` değişkenini ayarla. Skill bağlantıları klona işaret eder; `git pull` skill'i günceller, binary'yi güncellemek için `make install` komutunu yeniden çalıştır.

### Kaldırma

```bash
rm ~/.local/bin/codeagent-router ~/.agents/skills/codeagent-router ~/.claude/skills/codeagent-router
```

---

## Kullanım

```bash
codeagent-router status                                   # sağlayıcı başına kota
codeagent-router plan "Tidy the dashboard filters"
codeagent-router plan "Check the payment callback" --json
codeagent-router plan "Logo label" --only claudeAgent
codeagent-router plan "Report check" --skip codex --work hard --sensitive
echo "task text" | codeagent-router plan -                # metni kabuk geçmişine yazmaz

codeagent-router run "Explain the retry logic in api/client.go"    # salt okunur adımlar
codeagent-router run "Fix the off-by-one in pager.go" --write       # uygulama adımı dosya değiştirebilir
codeagent-router run "Tidy the filters" --prompt tuned.md --write  # planlanan model için yazdığın prompt'u gönder
codeagent-router run "Tidy the filters" --write --fallback          # kota bitince sıradakine geç
codeagent-router run --resume 20261221-145935-81486d                # duran görevi sürdür
codeagent-router tasks                                              # kayıtlı görevler ve adımları

codeagent-router catalog show                                       # kademe başına modeller
codeagent-router catalog check                                      # T3 Code'un listelediğiyle karşılaştır
codeagent-router catalog suggest                                    # listelenen yeni modellerle aday hazırla
codeagent-router catalog set codex light gpt-6.1-terra              # adayı elle hazırla
codeagent-router catalog apply                                      # kontrol geçerse kullan
codeagent-router catalog rollback                                   # önceki kataloğa dön

codeagent-router prefs                                              # tercihleriniz
codeagent-router prefs set order codex,claudeAgent                  # önce Codex planlansın
codeagent-router prefs set checkEffort high                         # kontroller high ile
codeagent-router prefs set split false                              # parça yok: işi tek model yapar
codeagent-router prefs reset                                        # varsayılanlara dön
```

Ajan oturumunda: plan almak için `$codeagent-router ile bu görevi yalnızca planla`, dağıtmak için `$codeagent-router ile bu görevi ajanlara dağıt ve kontrol et`. Kullanılan host ve izinler delegasyonu desteklemelidir.

`routes` listesinin ilk girdisi öneridir, diğerleri alternatiftir. Çıkış kodu 2, plan bulunamadığını ya da geçersiz argümanı gösterir.

---

## Nasıl Çalışır

1. Yerel T3 Code önbelleğindeki `claudeAgent`, `codex` ve `antigravity` JSON dosyalarını okur. Claude için genel pencereyi ve varsa oturumu kullanır. Codex için oturum ve haftalık pencerenin ikisi de gerekir.
2. Sağlayıcıları sıralar: önce normal kapasitedeki Claude ve Codex, sonra aynı ikisi ekonomi modunda, en son Antigravity. Sağlayıcılar arasında yüzdeler toplanmaz.
3. İşin sınıfına göre modelleri seçer:

   | İş | Claude | Codex |
   |---|---|---|
   | `light`: yazım hatası, yeniden adlandırma, tek satırlık değişiklik | Haiku `low` | Terra `low` |
   | `routine`: sebebi belli düzeltme, küçük özellik | Sonnet `medium` | Terra `medium` |
   | `large`: sınırları net büyük özellik | Opus `medium` planlar ve böler, parçaları Haiku ve Sonnet yapar, Opus `medium` ile kontrol eder | Sol `medium` planlar ve böler, parçaları Terra yapar, Sol `medium` ile kontrol eder |
   | `hard`: kök neden belirsiz ya da tasarım açık | Fable `high` tasarlar ve böler, parçaları Haiku ve Sonnet yapar, Opus `medium` ile kontrol eder | Astra `high` tasarlar ve böler, parçaları Terra yapar, Sol `medium` ile kontrol eder |

   Her sağlayıcı dört kademeyi doldurur: en güçlü (Fable, Astra), güçlü (Opus, Sol), günlük (Sonnet, Terra) ve hafif (Haiku, Terra). Sınıfı çağıran `--work` ile verir; verilmezse görev metni belirler ve varsayılan `routine` olur. Para, canlı veri, yetki, yayın ve silme işi hassas yapar (`--sensitive` ya da metinden tespit): sona güçlü modelin yaptığı bir kontrol eklenir, iş Claude'da çalışıyorsa ve Codex'in kotası varsa kontrolü Codex yapar; model değişmez. Kotanın %30'u ya da azı kaldığında iş `low` ile yapılır. Kota bu kadar azaldığında, sağlayıcı en güçlü modeli sunmadığında ya da Claude'un yalnız Fable için tuttuğu pencerede %10 ya da azı kaldığında tasarımı güçlü model yapar. Eşleşmeler üreticilerin önerilerine ve yazarın alışkanlığına dayanır; ölçüm değildir.

   Bu tabloyu üç şey değiştirir; biri devreye girdiğinde plan bunu yazar:

   - **Kota hızı.** Günlük hedef, kalan haftalık yüzdeden 10 puan düşülüp yenilenmeye kalan güne bölünerek bulunur. Günde 18 puan ve üstünde büyük ve zor işi en güçlü model kontrol eder; 6 ve altında rutin iş hafif modele gider ve tasarımı güçlü model yapar.
   - **Geçmiş görevler.** Bir sınıfın biten son 10 görevinden en az 4'ü varsa ve yarısı ya da fazlası daha güçlü model gerektirdiyse ya da kontrolden geri döndüyse, o sınıf bir üst kademede çalışır. Kontrol edilen son 5 `large` görevin hepsi onaylandıysa kontrol atlanır; hassas iş ve `hard` iş kontrolü korur.
   - **Tercihler.** `~/.codeagent-router/preferences.json`, `prefs set` ile değişir:

     | Ad | Varsayılan | Anlamı |
     |---|---|---|
     | `order` | katalog sırası | Sağlayıcılar, en çok tercih edilen önce |
     | `workEffort` | `medium` | İşin yapıldığı efor |
     | `checkEffort` | `medium` | Kontrolün ve büyük işi bölmenin eforu |
     | `designEffort` | `high` | Zor işin tasarlandığı efor |
     | `split` | `true` | Plan adımı işi parçalara bölebilir |
     | `crossCheck` | `true` | Claude'da yapılan hassas işi Codex kontrol eder |
     | `escalate` | `true` | Başarısız ya da reddedilen adım bir üst kademede tekrarlanır |
     | `learn` | `true` | Geçmiş görevler sınıfın kademesini ya da kontrolünü değiştirir |
     | `shift` | `true` | Kota hızı işi kademeler arasında kaydırır |

   Bilinmeyen hedef ya da desteklenmeyen efor seviyesi atlanır.
4. Planı yazdırır. `status` ve `plan` hiçbir şey başlatmaz.
5. `run`, planı sağlayıcının kendi programında adım adım yürütür ve her adıma öncekilerin sonucunu aktarır. Plan ve inceleme adımları her zaman salt okunurdur. Bir koşunun içinden başlatılan ikinci koşu reddedilir.
6. Orkestrayı program yönetir: adımları başlatır, sonuçları aktarır, kaydı tutar. Düşünme işini iki uçta büyük model yapar. Planı `PART light: …` ve `PART daily: …` gibi satırlarla bittiğinde her parça o kademenin modelinde ayrı bir adım olur; bu satırlar yoksa iş tek adım kalır. Kota ya da erişim dışında bir nedenle başarısız olan adımı bir üst model bir kez tekrarlar. Kontrol `VERDICT: CHANGES` ile bittiğinde bulduklarını bir üst model düzeltir ve kontrol bir kez daha çalışır; ikinci ret kaydedilir ve size bırakılır.

Günlük hedef, kalan haftalık yüzdeden 10 puan düşülüp kalan güne bölünerek bulunur. Bu bir göstergedir, ölçülmüş görev maliyeti değildir.

---

## Sınırlamalar

Adımın modeli, sağlayıcının bildirdiği hâliyle kaydedilir. Codex bunu bildirmez; kayıtta istenen model değil "not reported" görünür.

**Geçici çözüm:** önemliyse modeli Codex oturumunun kendisinden doğrula.

Antigravity koşuları uçtan uca doğrulanmadı; komutu `agy --help` çıktısına göre kuruldu.

**Geçici çözüm:** önce salt okunur bir `run --only antigravity` dene.

T3 Code önbellek biçimi iç yapıdır ve değişebilir.

**Geçici çözüm:** T3 Code güncellemesinden sonra `codeagent-router status` çalıştırıp kotaların hâlâ okunduğunu doğrula.

Kalan kota, API ücretlendirmesinin kapalı olduğunu kanıtlamaz.

**Geçici çözüm:** seçilen hesabın abonelikle oturum açtığını ayrıca doğrula.

---

## Katkıda Bulunma

```bash
git clone https://github.com/sametbrr/codeagent-router
cd codeagent-router
make test
make build          # bin/codeagent-router
```

---

## Lisans

MIT — bkz. [LICENSE](LICENSE).
