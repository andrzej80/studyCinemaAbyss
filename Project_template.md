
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
Для простоты дальнейшего обновления и развертывания вам как архитектуру необходимо так же реализовать helm-чарты для прокси-сервиса и проверить работу 

Для этого:
1. Перейдите в директорию helm и отредактируйте файл values.yaml

```yaml
# Proxy service configuration
proxyService:
  enabled: true
  image:
    repository: ghcr.io/db-exp/cinemaabysstest/proxy-service
    tag: latest
    pullPolicy: Always
  replicas: 1
  resources:
    limits:
      cpu: 300m
      memory: 256Mi
    requests:
      cpu: 100m
      memory: 128Mi
  service:
    port: 80
    targetPort: 8000
    type: ClusterIP
```

- Вместо ghcr.io/db-exp/cinemaabysstest/proxy-service напишите свой путь до образа для всех сервисов
- для imagePullSecret проставьте свое значение (скопируйте из конфигурации kubernetes)
  ```yaml
  imagePullSecrets:
      dockerconfigjson: ewoJImF1dGhzIjogewoJCSJnaGNyLmlvIjogewoJCQkiYXV0aCI6ICJaR0l0Wlhod09tZG9jRjl2UTJocVZIa3dhMWhKVDIxWmFVZHJOV2hRUW10aFVXbFZSbTVaTjJRMFNYUjRZMWM9IgoJCX0KCX0sCgkiY3JlZHNTdG9yZSI6ICJkZXNrdG9wIiwKCSJjdXJyZW50Q29udGV4dCI6ICJkZXNrdG9wLWxpbnV4IiwKCSJwbHVnaW5zIjogewoJCSIteC1jbGktaGludHMiOiB7CgkJCSJlbmFibGVkIjogInRydWUiCgkJfQoJfSwKCSJmZWF0dXJlcyI6IHsKCQkiaG9va3MiOiAidHJ1ZSIKCX0KfQ==
  ```

2. В папке ./templates/services заполните шаблоны для proxy-service.yaml и events-service.yaml (опирайтесь на свою kubernetes конфигурацию - смысл helm'а сделать шаблоны для быстрого обновления и установки)

```yaml
template:
    metadata:
      labels:
        app: proxy-service
    spec:
      containers:
       Тут ваша конфигурация
```

3. Проверьте установку
Сначала удалим установку руками

```bash
kubectl delete all --all -n cinemaabyss
kubectl delete  namespace cinemaabyss
```
Запустите 
```bash
helm install cinemaabyss .\src\kubernetes\helm --namespace cinemaabyss --create-namespace
```
Если в процессе будет ошибка
```code
[2025-04-08 21:43:38,780] ERROR Fatal error during KafkaServer startup. Prepare to shutdown (kafka.server.KafkaServer)
kafka.common.InconsistentClusterIdException: The Cluster ID OkOjGPrdRimp8nkFohYkCw doesn't match stored clusterId Some(sbkcoiSiQV2h_mQpwy05zQ) in meta.properties. The broker is trying to join the wrong cluster. Configured zookeeper.connect may be wrong.
```

Проверьте развертывание:
```bash
kubectl get pods -n cinemaabyss
minikube tunnel
```

Потом вызовите 
https://cinemaabyss.example.com/api/movies
и приложите скриншот развертывания helm и вывода https://cinemaabyss.example.com/api/movies


# Задание 5
Компания планирует активно развиваться и для повышения надежности, безопасности, реализации сетевых паттернов типа Circuit Breaker и канареечного деплоя вам как архитектору необходимо развернуть istio и настроить circuit breaker для monolith и movies сервисов.

```bash

helm repo add istio https://istio-release.storage.googleapis.com/charts
helm repo update

helm install istio-base istio/base -n istio-system --set defaultRevision=default --create-namespace
helm install istio-ingressgateway istio/gateway -n istio-system
helm install istiod istio/istiod -n istio-system --wait

helm install cinemaabyss .\src\kubernetes\helm --namespace cinemaabyss --create-namespace

kubectl label namespace cinemaabyss istio-injection=enabled --overwrite

kubectl get namespace -L istio-injection

kubectl apply -f .\src\kubernetes\circuit-breaker-config.yaml -n cinemaabyss

```

Тестирование

# fortio
```bash
kubectl apply -f https://raw.githubusercontent.com/istio/istio/release-1.25/samples/httpbin/sample-client/fortio-deploy.yaml -n cinemaabyss
```

# Get the fortio pod name
```bash
FORTIO_POD=$(kubectl get pod -n cinemaabyss | grep fortio | awk '{print $1}')

kubectl exec -n cinemaabyss $FORTIO_POD -c fortio -- fortio load -c 50 -qps 0 -n 500 -loglevel Warning http://movies-service:8081/api/movies
```
Например,

```bash
kubectl exec -n cinemaabyss fortio-deploy-b6757cbbb-7c9qg  -c fortio -- fortio load -c 50 -qps 0 -n 500 -loglevel Warning http://movies-service:8081/api/movies
```

Вывод будет типа такого

```bash
IP addresses distribution:
10.106.113.46:8081: 421
Code 200 : 79 (15.8 %)
Code 500 : 22 (4.4 %)
Code 503 : 399 (79.8 %)
```
Можно еще проверить статистику

```bash
kubectl exec -n cinemaabyss fortio-deploy-b6757cbbb-7c9qg -c istio-proxy -- pilot-agent request GET stats | grep movies-service | grep pending
```

И там смотрим 

```bash
cluster.outbound|8081||movies-service.cinemaabyss.svc.cluster.local;.upstream_rq_pending_total: 311 - столько раз срабатывал circuit breaker
You can see 21 for the upstream_rq_pending_overflow value which means 21 calls so far have been flagged for circuit breaking.
```

Приложите скриншот работы circuit breaker'а

Удаляем все
```bash
istioctl uninstall --purge
kubectl delete namespace istio-system
kubectl delete all --all -n cinemaabyss
kubectl delete namespace cinemaabyss
```
