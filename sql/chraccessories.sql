/*!40101 SET @OLD_CHARACTER_SET_CLIENT=@@CHARACTER_SET_CLIENT */;
/*!40101 SET @OLD_CHARACTER_SET_RESULTS=@@CHARACTER_SET_RESULTS */;
/*!40101 SET @OLD_COLLATION_CONNECTION=@@COLLATION_CONNECTION */;
/*!50503 SET NAMES utf8mb4 */;
/*!40103 SET @OLD_TIME_ZONE=@@TIME_ZONE */;
/*!40103 SET TIME_ZONE='+00:00' */;
/*!40014 SET @OLD_UNIQUE_CHECKS=@@UNIQUE_CHECKS, UNIQUE_CHECKS=0 */;
/*!40014 SET @OLD_FOREIGN_KEY_CHECKS=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */;
/*!40101 SET @OLD_SQL_MODE=@@SQL_MODE, SQL_MODE='NO_AUTO_VALUE_ON_ZERO' */;
/*!40111 SET @OLD_SQL_NOTES=@@SQL_NOTES, SQL_NOTES=0 */;

--
-- Table structure for table `chraccessories`
--

DROP TABLE IF EXISTS `chraccessories`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `chraccessories` (
  `accessoryID` int(10) unsigned NOT NULL DEFAULT 0,
  `accessoryName` varchar(100) NOT NULL DEFAULT '',
  PRIMARY KEY (`accessoryID`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `chraccessories`
--

LOCK TABLES `chraccessories` WRITE;
/*!40000 ALTER TABLE `chraccessories` DISABLE KEYS */;
INSERT INTO `chraccessories` VALUES (1,'None'),(2,'None2'),(3,'Sunglasses black'),(4,'Sunglasses brown'),(5,'Sunglasses green'),(6,'Sunglasses shiny'),(7,'Bone pierce'),(8,'Iron pierce'),(9,'Necklace'),(10,'Necklace green emerald'),(11,'Red stone'),(12,'Cheekpins'),(13,'Metal pins'),(14,'Pindevil'),(15,'Transparent mask'),(16,'Sunglasses'),(17,'smooth mask'),(18,'mask'),(19,'Grey metal mask'),(20,'Goatee'),(21,'Desert Mask'),(22,'implant01'),(23,'implant02'),(24,'implant03'),(25,'implant04'),(26,'implant05'),(27,'implant06'),(28,'implant07'),(29,'implant08'),(30,'implant09'),(31,'implant10'),(32,'implant11'),(33,'implant'),(34,'implant dark'),(35,'cyberimplant'),(36,'cyberimplant brushed bronze'),(37,'police');
/*!40000 ALTER TABLE `chraccessories` ENABLE KEYS */;
UNLOCK TABLES;

/*!40103 SET TIME_ZONE=@OLD_TIME_ZONE */;

/*!40101 SET SQL_MODE=@OLD_SQL_MODE */;
/*!40014 SET FOREIGN_KEY_CHECKS=@OLD_FOREIGN_KEY_CHECKS */;
/*!40014 SET UNIQUE_CHECKS=@OLD_UNIQUE_CHECKS */;
/*!40101 SET CHARACTER_SET_CLIENT=@OLD_CHARACTER_SET_CLIENT */;
/*!40101 SET CHARACTER_SET_RESULTS=@OLD_CHARACTER_SET_RESULTS */;
/*!40101 SET COLLATION_CONNECTION=@OLD_COLLATION_CONNECTION */;
/*!40111 SET SQL_NOTES=@OLD_SQL_NOTES */;
