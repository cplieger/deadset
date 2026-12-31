import { Controller, Get, Module, NestFactory } from "lib";
class Money { readonly n = 1; toJSON(): string { return "money"; } }
class Order { readonly total: Money; constructor(total: Money) { this.total = total; } }
@Controller("orders")
class Orders { @Get() find(): Order { const o = new Order(new Money()); if (o.total.n > 1) { throw new Error("x"); } return o; } }
@Module({ controllers: [Orders] })
class AppModule {}
const app = await NestFactory.create(AppModule);
await app.listen(3000);
