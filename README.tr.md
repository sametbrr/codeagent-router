[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

# codeagent-router

T3 Code'un bu makinede önbelleğe aldığı ajan kotalarını okur ve bir görevi hangi modelin çalıştıracağını planlar.

> 🇬🇧 For English see [README.md](README.md)

---

## Hızlı Başlangıç

```bash
git clone https://github.com/sametbrr/codeagent-router && cd codeagent-router
make install        # ~/.local/bin içine derler
codeagent-router status
codeagent-router plan "Tidy the dashboard filters"
```

Tek bir binary'dir; ağ, API anahtarı ve sürekli çalışan servis gerektirmez.

---

## Özellikler

- **Yerel kota okuma** — T3 Code önbelleğindeki Claude, Codex ve Antigravity kayıtlarını okur; hesaplarla hiçbir bağlantı kurmaz.
- **T3 Code olmadan da çalışır** — T3 Code'da bir sağlayıcının kaydı yoksa ama programı (`claude`, `codex`, `agy`) kuruluysa, sağlayıcı en sona planlanır ve kotası bilinmiyor olarak gösterilir.
- **Eski veri kullanılmaz** — 15 dakikadan eski ya da yenilenme zamanı geçmiş kayıt dikkate alınmaz.
- **Ekonomi ve rezerv seviyeleri** — en dar pencerede kalan %30 ve altı ekonomi, %10 ve altı rezerv sayılır.
- **Riske göre plan** — küçük işlerde tek model, standart işlerde bir uzman ile bir uygulayıcı, kritik işlerde bunlara ek bağımsız inceleme.
- **Ajan skill'i** — `skills/codeagent-router`, bir ajanın aynı kurallarla görev planlamasını ya da dağıtmasını sağlar.
- **Hiçbir şey saklanmaz** — CLI görev metnini kaydetmez.

---

## Gereksinimler

- Derlemek için Go 1.26 veya üstü (yalnızca standart kütüphane)
- Kota değerleri için T3 Code. O olmadan da plan çalışır, kotalar bilinmiyor görünür

---

## Kurulum

```bash
git clone https://github.com/sametbrr/codeagent-router && cd codeagent-router
make install          # codeagent-router komutunu ~/.local/bin içine kurar
make install-skill    # skill'i ~/.agents/skills ve ~/.claude/skills altına bağlar
```

Klon olmadan, binary içindeki skill kopyasını yazabilir:

```bash
codeagent-router install-skill ~/.agents/skills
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
```

Ajan oturumunda: plan almak için `$codeagent-router ile bu görevi yalnızca planla`, dağıtmak için `$codeagent-router ile bu görevi ajanlara dağıt ve kontrol et`. Kullanılan host ve izinler delegasyonu desteklemelidir.

`routes` listesinin ilk girdisi öneridir, diğerleri alternatiftir. Çıkış kodu 2, plan bulunamadığını ya da geçersiz argümanı gösterir.

---

## Nasıl Çalışır

1. Yerel T3 Code önbelleğindeki `claudeAgent`, `codex` ve `antigravity` JSON dosyalarını okur. Claude için genel pencereyi ve varsa oturumu kullanır. Codex için oturum ve haftalık pencerenin ikisi de gerekir.
2. Sağlayıcıları sıralar: önce normal kapasitedeki Claude ve Codex, sonra aynı ikisi ekonomi modunda, en son Antigravity. Sağlayıcılar arasında yüzdeler toplanmaz.
3. Riski basit sözcük kurallarıyla tahmin eder. Kritik olarak tespit edilen görev düşürülemez. Bilinmeyen hedef ya da desteklenmeyen efor seviyesi atlanır.
4. Planı yazdırır. CLI görev başlatmaz, aktif modeli değiştirmez, yarım kalmış işi sürdürmez.

Günlük hedef, kalan haftalık yüzdeden 10 puan düşülüp kalan güne bölünerek bulunur. Bu bir göstergedir, ölçülmüş görev maliyeti değildir.

---

## Sınırlamalar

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
