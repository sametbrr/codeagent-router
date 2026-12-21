---
name: codeagent-router
description: T3 ortamında kota ve efora göre Claude, Codex ve Antigravity arasında görev planı, yedek rota veya açıkça istenen ajan orkestrasyonu için kullan. Sıradan kod görevlerinde kendiliğinden devreye girme.
---
# CodeAgent Router

- Kota soruluyorsa yalnızca `~/.local/bin/codeagent-router status --json` çalıştır. Kalan yüzdeleri ayrı pencerelerde, kontrol ve yenilenme saatleriyle bildir. Unknown, offline ve stale durumlarını tükenmiş gibi sunma.
- Plan için görevden hassas bilgileri çıkar. Kısa özeti güvenli stdin ile `~/.local/bin/codeagent-router plan - --json` komutuna ver. Kabuk komutuna kullanıcı metni ekleme. Görevin etkisini ayrıca değerlendir. Para, canlı veri, yetki, yayın ve silme için --risk critical kullan. Belirli sağlayıcı istendiyse --only ile sınırla. wait dönerse dur.
- Kullanıcı yalnızca plan veya inceleme istiyorsa görev başlatma. Yürütme ve ajan kullanımı açıkça istendiğinde geçerli ortamın delegasyon talimatlarını izle. Alt ajan kendi alt ajanını açmaz. İlk rotadaki her step.target sağlayıcı, model ve eforu belirtir. T3 destekliyorsa hedefi delegate_task target olarak kullan. Desteklenmeyen modeli kendiliğinden değiştirme. Ana oturumun modeli seçilen hedefle eşleşmiyorsa eforun gerçekten değiştiğini varsayma.
- Uzman rolünü işten seç. Veri ve finans için bağımsız örnek hesap, arayüz için mevcut bileşen ve ekran akışı, dağıtım için çalışan sürüm, diğer işlerde tekrar üretim ve regresyon ölçütü iste.
- plan ve plan_and_accept aşamasında uzmandan kapsam, izinli dosyalar, risk ve kabul testlerini salt okunur çıkarmasını iste. implement aşamasında yalnız gerekli plan ve ilgili dosyaları aktar. Tek yazara izin ver. implement_and_test küçük işte aynı uygulayıcıya testi de yaptır. Standartta yönetici test sonucunu plana göre denetler. review için ayrı salt okunur incelemede ilk isteği, değişiklikleri, kanıtı ve varsa itirazları ver. Kritik adımlarda incelemeyi atlama.
- Her yeni dağıtımda kotayı yenile. Aynı hataya en fazla bir düzeltme ver. Kota değişirse otomatik geçiş yalnız kullanıcı bu sağlayıcılar arası devri açıkça istediyse ve çalışma ortamı izin veriyorsa yapılır. Önce çalışan görevin durumunu kesinleştir. Gerekirse --skip ile tükenen sağlayıcıyı dışla. Amaç, fark, son test ve kalan adımı aktar. Belirsiz bir tahsilatı veya yazmayı tekrar etme.
- Ek kredi, API, commit, push, dağıtım ve canlı değişiklik için bu skill tek başına izin vermez. Sonuçta gerçekten kullanılan model, doğrulanan sonuç ve açık kalanları belirt.
