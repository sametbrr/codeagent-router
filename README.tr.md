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
- **Riske göre plan** — küçük işlerde tek model, standart işlerde bir uzman ile bir uygulayıcı, kritik işlerde bunlara ek bağımsız inceleme.
- **Ajan skill'i** — `skills/codeagent-router`, bir ajanın aynı kurallarla görev planlamasını ya da dağıtmasını sağlar.
- **Planı yürütür** — `run`, her adımı planlanan model ve eforla `claude`, `codex` ya da `agy` içinde başlatır; `--write` verilmedikçe salt okunurdur ve neyin istendiğini, sağlayıcının neyi bildirdiğini kaydeder.
- **API anahtarı değil abonelik** — API anahtarı değişkenleri adımlardan çıkarılır ve kayıtta listelenir.
- **Yedek sağlayıcı ve devam** — `--fallback` ile kota bitince adım sıradaki sağlayıcıya geçer; biten adımlar iki kez çalışmaz, yarıda kesilen yazma adımı `--retry-uncertain` olmadan tekrarlanmaz.
- **Model kataloğu** — her rolün arkasındaki model, denetlenen bir aday üzerinden değiştirilir ve geri alınabilir.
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
codeagent-router plan "Report check" --skip codex --risk critical
echo "task text" | codeagent-router plan -                # metni kabuk geçmişine yazmaz

codeagent-router run "Explain the retry logic in api/client.go"    # salt okunur adımlar
codeagent-router run "Fix the off-by-one in pager.go" --write       # uygulama adımı dosya değiştirebilir
codeagent-router run "Tidy the filters" --prompt tuned.md --write  # planlanan model için yazdığın prompt'u gönder
codeagent-router run "Tidy the filters" --write --fallback          # kota bitince sıradakine geç
codeagent-router run --resume 20261221-145935-81486d                # duran görevi sürdür
codeagent-router tasks                                              # kayıtlı görevler ve adımları

codeagent-router catalog show                                       # rol başına modeller
codeagent-router catalog check                                      # T3 Code'un listelediğiyle karşılaştır
codeagent-router catalog set codex implementer gpt-6.1-terra        # aday hazırla
codeagent-router catalog apply                                      # kontrol geçerse kullan
codeagent-router catalog rollback                                   # önceki kataloğa dön
```

Ajan oturumunda: plan almak için `$codeagent-router ile bu görevi yalnızca planla`, dağıtmak için `$codeagent-router ile bu görevi ajanlara dağıt ve kontrol et`. Kullanılan host ve izinler delegasyonu desteklemelidir.

`routes` listesinin ilk girdisi öneridir, diğerleri alternatiftir. Çıkış kodu 2, plan bulunamadığını ya da geçersiz argümanı gösterir.

---

## Nasıl Çalışır

1. Yerel T3 Code önbelleğindeki `claudeAgent`, `codex` ve `antigravity` JSON dosyalarını okur. Claude için genel pencereyi ve varsa oturumu kullanır. Codex için oturum ve haftalık pencerenin ikisi de gerekir.
2. Sağlayıcıları sıralar: önce normal kapasitedeki Claude ve Codex, sonra aynı ikisi ekonomi modunda, en son Antigravity. Sağlayıcılar arasında yüzdeler toplanmaz.
3. Riski basit sözcük kurallarıyla tahmin eder. Kritik olarak tespit edilen görev düşürülemez. Bilinmeyen hedef ya da desteklenmeyen efor seviyesi atlanır.
4. Planı yazdırır. `status` ve `plan` hiçbir şey başlatmaz.
5. `run`, planı sağlayıcının kendi programında adım adım yürütür ve her adıma öncekilerin sonucunu aktarır. Plan ve inceleme adımları her zaman salt okunurdur. Bir koşunun içinden başlatılan ikinci koşu reddedilir.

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
