.PHONY: build up down logs restart

build:
	docker-compose build

up:
	docker-compose --profile dev up

down:
	docker-compose down

logs:
	docker-compose logs -f

restart: down build up