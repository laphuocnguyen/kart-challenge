# Overview of Basic Requirements
Implement APIs according to the OpenAPI specification.

Investigate how to design Promo Code validation effectively and appropriately based on the reference dataset

Build demo UI using ReactJS

**Application Architecture Overview**

![Architecture Overview](assets/architecture.jpg)

The Kart service is designed using a microservices architecture, allowing it to scale horizontally as user traffic grows. It leverages infrastructure platforms such as AWS EKS or Google Kubernetes Engine (GKE).
 
**Research and design solutions for Promotion Code handling**

- Each promotion code file is a ZIP archive with over 100 million data entries.

- How to design a solution that optimizes storage and validation and supports horizontal scaling.

**Potential solutions to consider**

- For each client request, read data directly from the ZIP file, perform a data lookup within the file, and apply the validation rules: This approach is not recommended, as performing lookups on a file containing more than 100 million records would result in significant latency, I/O overhead, and bandwidth constraints. Furthermore, in a horizontally scaled environment, managing concurrent access from multiple application instances would introduce additional complexity.

- Using a Map or Sharded Slice data structure: The application would consume a significant amount of RAM at startup, making this approach unsuitable.

- Minimal Perfect Hash: This approach is well-suited for the problem and offers excellent storage efficiency. However, it is not selected because updating the promotion validation dataset would be time-consuming, and implementing rolling updates would add significant operational complexity.

- Shard Slice Persist: This approach ensures full accuracy without requiring the entire dataset to be loaded into memory. However, it presents challenges in database sharding and horizontal scalability.

- Bitmap: This approach offers excellent storage optimization and high-performance lookups for large datasets. However, it is only applicable when identifiers are sequential or fall within a well-defined range. In our case, promotion codes are randomly generated and do not belong to a predictable range, making this solution unsuitable for the problem.

- Bloom Filter: This approach ensures storage optimization for large datasets and provides fast lookup performance. It is the selected solution for this problem. However, several considerations must be taken into account:

   -> It does not support deletion or updates of promotion codes.

   -> It requires accepting a certain level of false positives.

   -> Using an in-memory Bloom filter: The application would consume a significant amount of RAM to store the dataset. One possible approach is to build the Bloom filter data into the application image to support scaling out, but this adds considerable operational complexity. Additionally, it is difficult to verify whether the built Bloom filter dataset is complete and accurate, or whether any data loss or corruption has occurred.
   
   -> Using Redis-based Bloom filter: This avoids consuming application RAM but requires additional Redis database resources. However, it simplifies horizontal scaling, as newly started instances can initialize quickly. Furthermore, it allows easier verification and querying of promotion code data used to build the Bloom filter.
   ![promotion code 1](assets/filter1.PNG)
   ![promotion code 2](assets/filter2.PNG)
   ![promotion code 3](assets/filter3.PNG)

- Cuckoo Filter: This approach is similar to a Bloom Filter and supports deletion and updates. However, it is not selected because it does not offer built-in support for persistent storage in a database like Redis, which is required in our architecture.

**How to Run and Test the Application on Your Local Machine**

Place couponbase1.gz, couponbase2.gz, couponbase3.gz at: 
```
api/promotiondata/
```

### With docker

- If Docker has already been set up, run make up for the service first, and then run the same command for the UI.
```sh
make up
```

### Without docker

Edit config.ini (dev)

```ini
[Database - MySQL]
User = root
Password = secret
Host = localhost
Port = 3306
Name = kart

[Database -Redis]
Host = localhost
Port = 6379

```

Run

```sh
go get
air
```

Or

```sh
go run main.go
```
make 

Server logs after successful build
![server log](assets/serverlog.PNG)

Kart UI after successful startup
![UI screen 1](assets/UI1.PNG)
![UI screen 2](assets/UI2.PNG)