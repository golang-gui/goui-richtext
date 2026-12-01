package richtext

import "github.com/golang-gui/goui/mlang"

var commandLabels = [...]mlang.Getter{
	mlang.String(mlang.En("Undo"), mlang.ZhCN("撤销"), mlang.Ja("元に戻す"), mlang.Ko("실행 취소"), mlang.De("Rückgängig"), mlang.Fr("Annuler"), mlang.Ru("Отменить"), mlang.Ar("تراجع")),
	mlang.String(mlang.En("Redo"), mlang.ZhCN("重做"), mlang.Ja("やり直す"), mlang.Ko("다시 실행"), mlang.De("Wiederholen"), mlang.Fr("Rétablir"), mlang.Ru("Повторить"), mlang.Ar("إعادة")),
	mlang.String(mlang.En("Cut"), mlang.ZhCN("剪切"), mlang.Ja("切り取り"), mlang.Ko("잘라내기"), mlang.De("Ausschneiden"), mlang.Fr("Couper"), mlang.Ru("Вырезать"), mlang.Ar("قص")),
	mlang.String(mlang.En("Copy"), mlang.ZhCN("复制"), mlang.Ja("コピー"), mlang.Ko("복사"), mlang.De("Kopieren"), mlang.Fr("Copier"), mlang.Ru("Копировать"), mlang.Ar("نسخ")),
	mlang.String(mlang.En("Paste"), mlang.ZhCN("粘贴"), mlang.Ja("貼り付け"), mlang.Ko("붙여넣기"), mlang.De("Einfügen"), mlang.Fr("Coller"), mlang.Ru("Вставить"), mlang.Ar("لصق")),
	mlang.String(mlang.En("Delete"), mlang.ZhCN("删除"), mlang.Ja("削除"), mlang.Ko("삭제"), mlang.De("Löschen"), mlang.Fr("Supprimer"), mlang.Ru("Удалить"), mlang.Ar("حذف")),
	mlang.String(mlang.En("Select All"), mlang.ZhCN("全选"), mlang.Ja("すべて選択"), mlang.Ko("모두 선택"), mlang.De("Alles auswählen"), mlang.Fr("Tout sélectionner"), mlang.Ru("Выделить всё"), mlang.Ar("تحديد الكل")),
}

var linkLabels = [...]mlang.Getter{
	mlang.String(mlang.En("Open Link"), mlang.ZhCN("打开链接"), mlang.Ja("リンクを開く"), mlang.Ko("링크 열기"), mlang.De("Link öffnen"), mlang.Fr("Ouvrir le lien"), mlang.Ru("Открыть ссылку"), mlang.Ar("فتح الرابط")),
	mlang.String(mlang.En("Copy Link Address"), mlang.ZhCN("复制链接地址"), mlang.Ja("リンクのアドレスをコピー"), mlang.Ko("링크 주소 복사"), mlang.De("Link-Adresse kopieren"), mlang.Fr("Copier l’adresse du lien"), mlang.Ru("Копировать адрес ссылки"), mlang.Ar("نسخ عنوان الرابط")),
	mlang.String(mlang.En("Edit Link"), mlang.ZhCN("编辑链接"), mlang.Ja("リンクを編集"), mlang.Ko("링크 편집"), mlang.De("Link bearbeiten"), mlang.Fr("Modifier le lien"), mlang.Ru("Изменить ссылку"), mlang.Ar("تحرير الرابط")),
	mlang.String(mlang.En("Remove Link"), mlang.ZhCN("移除链接"), mlang.Ja("リンクを解除"), mlang.Ko("링크 제거"), mlang.De("Link entfernen"), mlang.Fr("Supprimer le lien"), mlang.Ru("Удалить ссылку"), mlang.Ar("إزالة الرابط")),
}

var tableLabels = [...]mlang.Getter{
	mlang.String(mlang.En("Insert Row Above"), mlang.ZhCN("在上方插入行"), mlang.Ja("上に行を挿入"), mlang.Ko("위에 행 삽입"), mlang.De("Zeile oberhalb einfügen"), mlang.Fr("Insérer une ligne au-dessus"), mlang.Ru("Вставить строку выше"), mlang.Ar("إدراج صف أعلى")),
	mlang.String(mlang.En("Insert Row Below"), mlang.ZhCN("在下方插入行"), mlang.Ja("下に行を挿入"), mlang.Ko("아래에 행 삽입"), mlang.De("Zeile unterhalb einfügen"), mlang.Fr("Insérer une ligne en dessous"), mlang.Ru("Вставить строку ниже"), mlang.Ar("إدراج صف أسفل")),
	mlang.String(mlang.En("Delete Current Row"), mlang.ZhCN("删除当前行"), mlang.Ja("現在の行を削除"), mlang.Ko("현재 행 삭제"), mlang.De("Aktuelle Zeile löschen"), mlang.Fr("Supprimer la ligne actuelle"), mlang.Ru("Удалить текущую строку"), mlang.Ar("حذف الصف الحالي")),
	mlang.String(mlang.En("Insert Column Left"), mlang.ZhCN("在左侧插入列"), mlang.Ja("左に列を挿入"), mlang.Ko("왼쪽에 열 삽입"), mlang.De("Spalte links einfügen"), mlang.Fr("Insérer une colonne à gauche"), mlang.Ru("Вставить столбец слева"), mlang.Ar("إدراج عمود إلى اليسار")),
	mlang.String(mlang.En("Insert Column Right"), mlang.ZhCN("在右侧插入列"), mlang.Ja("右に列を挿入"), mlang.Ko("오른쪽에 열 삽입"), mlang.De("Spalte rechts einfügen"), mlang.Fr("Insérer une colonne à droite"), mlang.Ru("Вставить столбец справа"), mlang.Ar("إدراج عمود إلى اليمين")),
	mlang.String(mlang.En("Delete Current Column"), mlang.ZhCN("删除当前列"), mlang.Ja("現在の列を削除"), mlang.Ko("현재 열 삭제"), mlang.De("Aktuelle Spalte löschen"), mlang.Fr("Supprimer la colonne actuelle"), mlang.Ru("Удалить текущий столбец"), mlang.Ar("حذف العمود الحالي")),
	mlang.String(mlang.En("Default Column Alignment"), mlang.ZhCN("列默认对齐"), mlang.Ja("列の既定の配置"), mlang.Ko("열 기본 정렬"), mlang.De("Standard-Spaltenausrichtung"), mlang.Fr("Alignement de colonne par défaut"), mlang.Ru("Выравнивание столбца по умолчанию"), mlang.Ar("محاذاة العمود الافتراضية")),
	mlang.String(mlang.En("Align Column Left"), mlang.ZhCN("列左对齐"), mlang.Ja("列を左揃え"), mlang.Ko("열 왼쪽 정렬"), mlang.De("Spalte links ausrichten"), mlang.Fr("Aligner la colonne à gauche"), mlang.Ru("Выровнять столбец по левому краю"), mlang.Ar("محاذاة العمود لليسار")),
	mlang.String(mlang.En("Center Column"), mlang.ZhCN("列居中"), mlang.Ja("列を中央揃え"), mlang.Ko("열 가운데 정렬"), mlang.De("Spalte zentrieren"), mlang.Fr("Centrer la colonne"), mlang.Ru("Выровнять столбец по центру"), mlang.Ar("توسيط العمود")),
	mlang.String(mlang.En("Align Column Right"), mlang.ZhCN("列右对齐"), mlang.Ja("列を右揃え"), mlang.Ko("열 오른쪽 정렬"), mlang.De("Spalte rechts ausrichten"), mlang.Fr("Aligner la colonne à droite"), mlang.Ru("Выровнять столбец по правому краю"), mlang.Ar("محاذاة العمود لليمين")),
	mlang.String(mlang.En("Select Entire Table"), mlang.ZhCN("选择整个表格"), mlang.Ja("表全体を選択"), mlang.Ko("전체 표 선택"), mlang.De("Gesamte Tabelle auswählen"), mlang.Fr("Sélectionner tout le tableau"), mlang.Ru("Выделить всю таблицу"), mlang.Ar("تحديد الجدول بالكامل")),
	mlang.String(mlang.En("Delete Table"), mlang.ZhCN("删除表格"), mlang.Ja("表を削除"), mlang.Ko("표 삭제"), mlang.De("Tabelle löschen"), mlang.Fr("Supprimer le tableau"), mlang.Ru("Удалить таблицу"), mlang.Ar("حذف الجدول")),
}

var imageLabels = [...]mlang.Getter{
	mlang.String(mlang.En("Edit Image…"), mlang.ZhCN("编辑图片…"), mlang.Ja("画像を編集…"), mlang.Ko("이미지 편집…"), mlang.De("Bild bearbeiten…"), mlang.Fr("Modifier l’image…"), mlang.Ru("Изменить изображение…"), mlang.Ar("تحرير الصورة…")),
	mlang.String(mlang.En("Delete Image"), mlang.ZhCN("删除图片"), mlang.Ja("画像を削除"), mlang.Ko("이미지 삭제"), mlang.De("Bild löschen"), mlang.Fr("Supprimer l’image"), mlang.Ru("Удалить изображение"), mlang.Ar("حذف الصورة")),
	mlang.String(mlang.En("Reload This Image"), mlang.ZhCN("重新加载此图片"), mlang.Ja("この画像を再読み込み"), mlang.Ko("이 이미지 다시 불러오기"), mlang.De("Dieses Bild neu laden"), mlang.Fr("Recharger cette image"), mlang.Ru("Перезагрузить изображение"), mlang.Ar("إعادة تحميل هذه الصورة")),
}

var imageRetryLabel = mlang.String(mlang.En("Retry loading"), mlang.ZhCN("重试加载"), mlang.Ja("再試行"), mlang.Ko("다시 시도"), mlang.De("Erneut laden"), mlang.Fr("Réessayer"), mlang.Ru("Повторить загрузку"), mlang.Ar("إعادة المحاولة"))
var imagePlaceholderLabel = mlang.String(mlang.En("Image · "), mlang.ZhCN("图片 · "), mlang.Ja("画像 · "), mlang.Ko("이미지 · "), mlang.De("Bild · "), mlang.Fr("Image · "), mlang.Ru("Изображение · "), mlang.Ar("صورة · "))
var imageLoadingLabel = mlang.String(mlang.En("Loading image · "), mlang.ZhCN("正在加载图片 · "), mlang.Ja("画像を読み込み中 · "), mlang.Ko("이미지 불러오는 중 · "), mlang.De("Bild wird geladen · "), mlang.Fr("Chargement de l’image · "), mlang.Ru("Загрузка изображения · "), mlang.Ar("جارٍ تحميل الصورة · "))
var imageFailedLabel = mlang.String(mlang.En("Image unavailable · "), mlang.ZhCN("图片未加载 · "), mlang.Ja("画像を読み込めません · "), mlang.Ko("이미지를 불러올 수 없음 · "), mlang.De("Bild nicht geladen · "), mlang.Fr("Image indisponible · "), mlang.Ru("Изображение не загружено · "), mlang.Ar("الصورة غير متاحة · "))
