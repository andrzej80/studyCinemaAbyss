
## Задание 1

### Исходное состояние

Сейчас КиноБездна - монолит на Go с одной базой PostgreSQL, в которой лежат данные всех доменов. Почти все вызовы синхронные, асинхронно работает только обмен с внешней рекомендательной системой через её RabbitMQ. Монолит также обращается к платёжной системе, онлайн-кинотеатрам и хранилищу S3. Зрители пользуются телефонами, ноутбуками и смарт ТВ, которым нужны разные интерфейсы и разный объём данных.

### Домены

У каждого доменного сервиса своя база данных. К чужим данным сервис обращается только через API или события.

| Домен | За что отвечает |
|---|---|
| Пользователи | Регистрация, вход, профили |
| Фильмы | Метаданные, жанры, актёры, оценки, избранное |
| Видео | Доступ к просмотру, ссылки на видео в S3 и онлайн-кинотеатрах, история просмотров |
| Подписки и скидки | Тарифы, скидки, срок действия, автопродление |
| Платежи | Проведение и история платежей |
| Рекомендации | Обмен с внешней рекомендательной системой, хранение подборок |
| События | Приём событий через API, запись событий всех топиков в лог |

На диаграмме каждому домену соответствует один сервис со своей базой данных. Исключение - домен «События»: в него входят сервис событий и Kafka, отдельной базы у него нет.

Скидки остались вместе с подписками, потому что они влияют только на цену подписки.

### Клиенты и единая точка вызова

- **BFF.** У мобильного, ТВ и веб-приложения свой BFF. Он собирает данные нескольких сервисов в один ответ и отдаёт столько, сколько нужно устройству. Бизнес-логики в BFF нет.
- **API Gateway.** Все BFF вызывают сервисы только через шлюз `proxy-service`. Он проверяет токен и направляет запросы `/api/*` в нужный сервис. REST API компании при этом сохраняется.

### Взаимодействие сервисов

- **Синхронно, REST** - когда ответ нужен сразу. Сервис видео проверяет подписку, сервис подписок создаёт платёж.
- **Асинхронно, Kafka** - когда о событии нужно сообщить другим. Топики: `user-events`, `movie-events`, `payment-events`. Например, подписка активируется после события об успешной оплате.

### ACL для внешних систем

- **Рекомендательная система.** Отдельный сервис рекомендаций читает `movie-events`, передаёт их во внешнюю систему через её RabbitMQ в нужном формате и сохраняет полученные подборки. Если она недоступна, зритель видит последнюю сохранённую подборку.
- **Онлайн-кинотеатры.** ACL - это модуль внутри сервиса видео. Он приводит API разных кинотеатров к одному виду.
- **Платёжная система.** ACL - это модуль внутри сервиса платежей, потому что с этой системой работает только он.

При смене поставщика меняется только ACL, остальные сервисы не затрагиваются.

RabbitMQ и Kafka не дублируют друг друга: RabbitMQ принадлежит внешней рекомендательной системе, а Kafka связывает сервисы КиноБездны.

### Переход от монолита

На диаграмме показано целевое состояние, поэтому монолита на ней нет. Домены выносятся по одному по паттерну Strangler Fig: API Gateway постепенно переводит трафик с монолита на новый сервис. Первым вынесен сервис фильмов.

[Диаграмма контейнеров To-Be (PlantUML)](schemas/container/CinemaAbyss_ToBe.puml)



## Задание 2

### Proxy

[Код прокси-сервиса](src/microservices/proxy) - API Gateway на Go, единая точка вызова монолита и микросервисов. Он постепенно переводит запросы `/api/movies` с монолита на `movies-service`. Долю запросов задаёт `MOVIES_MIGRATION_PERCENT`, постепенный режим включает `GRADUAL_MIGRATION`. Запросы `/api/events` идут в сервис событий, остальные - в монолит.

### Kafka

[Код сервиса событий](src/microservices/events) - MVP на Go для проверки работы с Kafka. Он принимает события фильмов, пользователей и платежей через API, пишет их в топики, сам же читает и выводит в лог.

### Проверка

Результат `npm run test:local`: Postman-тесты монолита, `movies-service`, сервиса событий и прокси проходят без ошибок.

![Результат Postman-тестов](screenshots/postman-tests.png)

Топики в Kafka UI после тестов: события дошли до `movie-events`, `user-events` и `payment-events`.

![Топики Kafka](screenshots/kafka-topics.png)

## Задание 3
### CI/CD

[docker-build-push.yml](.github/workflows/docker-build-push.yml) - собирает образы монолита, `movies-service`, `proxy-service` и `events-service` и публикует их в `ghcr.io`. [api-tests.yml](.github/workflows/api-tests.yml) - поднимает систему через docker compose и запускает Postman-тесты. Оба запускаются на PR в `main` и на пуш в `main`.

### Kubernetes

[Манифесты](src/kubernetes) - развёртывание системы в кластере. Для `proxy-service` и `events-service` добавлены Deployment и Service. [ingress.yaml](src/kubernetes/ingress.yaml) направляет `/api/events` в сервис событий, остальные запросы - в прокси. Доля трафика на `movies-service` задаётся в [configmap.yaml](src/kubernetes/configmap.yaml).

### Проверка

Ответ `/api/movies` через Ingress и прокси. Заголовок `X-Upstream` показывает, что запрос обработал `movies-service`: в `configmap.yaml` задано 100% трафика.

![Список фильмов из Kubernetes](screenshots/k8s-movies.png)

Логи `events-service` после `npm run test:kubernetes`: каждое событие записано в Kafka (`produced`) и прочитано обратно (`consumed`).

![Логи events-service](screenshots/k8s-events-logs.png)

## Задание 4

[Helm-чарт](src/kubernetes/helm) - устанавливает всю систему одной командой:

```bash
helm install cinemaabyss ./src/kubernetes/helm --namespace cinemaabyss --create-namespace
```

Для [proxy-service](src/kubernetes/helm/templates/services/proxy-service.yaml) и [events-service](src/kubernetes/helm/templates/services/events-service.yaml) добавлены шаблоны Deployment и Service. Образы, ресурсы, порты и доля трафика на `movies-service` задаются в [values.yaml](src/kubernetes/helm/values.yaml). Образы публичные, поэтому секрет не обязателен и создаётся только если передать `imagePullSecrets.dockerconfigjson`.

### Проверка

Релиз Helm установлен, все поды запущены.

![Развёртывание через Helm](screenshots/helm-deploy.png)

Ответ `/api/movies` через Ingress и прокси, запрос обработал `movies-service`.

![Список фильмов после установки через Helm](screenshots/helm-movies.png)

## Задание 5

В кластер установлен Istio 1.32.2 (`istio-base` и `istiod`). Для пространства `cinemaabyss` включено автоматическое добавление sidecar, через него идёт трафик между сервисами.

[circuit-breaker-config.yaml](src/kubernetes/circuit-breaker-config.yaml) - правила circuit breaker для `monolith` и `movies-service`:

- `connectionPool` - ограничивает число соединений и очередь, лишние запросы сразу получают 503 и не доходят до сервиса.
- `outlierDetection` - на 30 секунд исключает под, который 5 раз подряд ответил ошибкой 5xx.

Лимиты выставлены для демонстрации работы circuit breaker.

```bash
kubectl label namespace cinemaabyss istio-injection=enabled --overwrite
kubectl rollout restart deployment -n cinemaabyss
kubectl apply -f src/kubernetes/circuit-breaker-config.yaml -n cinemaabyss
```

### Проверка

Нагрузка на `movies-service` через `fortio`: 500 запросов в 50 потоков.

| | Код 200 | Код 503 |
|---|---|---|
| Без circuit breaker | 500 (100%) | 0 |
| С circuit breaker | 15 (3%) | 485 (97%) |

Счётчик `upstream_rq_pending_overflow` показывает, сколько запросов отклонил circuit breaker. На скриншоте он накоплен за два запуска.

![Работа circuit breaker](screenshots/circuit-breaker.png)
