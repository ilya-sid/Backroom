# Backroom

Консоль для одного сервера. В первом варианте отдельные плитки носителей и мониторинга занимали весь верх экрана. Выбрал общую приборную полосу с одинаковым масштабом индикаторов, чтобы каталог и сеансы оставались на виду.

    [ B▸ Backroom | время · аптайм | система | Kuma | оформление и действия ]
    [ избранное с локальными пиктограммами                                  ]
    [ процессор | память | SSD | HDD | поток данных                         ]
    [ каталог в две колонки       | активные подключения | пять лидеров     ]
    [                             | музыкальная коллекция | загрузки        ]
    [ клавиши и состояние соединения                                        ]

Classic Blue использует фон #071445, поверхность #0b205d, линии #476fba, текст #edf4ff, выделение #61ebff и вторичные подписи #abc3f3. Тонкие ступенчатые графики, пиксельная монограмма B с курсором, шкалы по 20 делений, общая строка горячих клавиш. Подписи слева, табличные значения справа. JetBrains Mono Regular хранится в приложении.

Источники решений

- [Glance](https://github.com/glanceapp/glance) и [Homepage](https://github.com/gethomepage/homepage) подсказали отдельные сроки кэширования и разделение ссылок и интеграций.
- [Homarr](https://github.com/homarr-labs/homarr) и [Dashy](https://github.com/Lissy93/dashy) дали ориентир для редактирования сетки и независимых тем.
- [Cockpit](https://github.com/cockpit-project/cockpit) и [btop](https://github.com/aristocratos/btop) подсказали прямое использование системных источников, клавиатурное управление и детализацию по выбору строки.
- [Beszel](https://github.com/henrygd/beszel) и [Netdata](https://github.com/netdata/netdata) полезны для выбора агрегации истории, локальных порогов и общего сборщика.
- [Prometheus Integration](https://github.com/louislam/uptime-kuma/wiki/Prometheus-Integration) описывает авторизацию и формат данных Kuma.
- [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono) распространяется по SIL OFL, текст лицензии в web/OFL.txt. Сравнил также PT Mono и IBM Plex Mono. В проверенных подмножествах Fontsource не хватало горизонтальных стрелок.
